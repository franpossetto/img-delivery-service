package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

type stubProcessor struct {
	readyErr     error
	probeErr     error
	transformErr error
	blockCh      chan struct{}
}

func (p *stubProcessor) Probe(_ context.Context, _ []byte) (domain.ImageMeta, error) {
	if p.blockCh != nil {
		<-p.blockCh
	}
	if p.probeErr != nil {
		return domain.ImageMeta{}, p.probeErr
	}
	return domain.ImageMeta{Format: "jpeg", Width: 1000, Height: 800}, nil
}

func (p *stubProcessor) Transform(_ context.Context, _ []byte, _ domain.ImageMeta, spec domain.VariantSpec) (domain.EncodedVariant, error) {
	if p.transformErr != nil {
		return domain.EncodedVariant{}, p.transformErr
	}
	fmtOut := spec.Format
	if fmtOut == "original" {
		fmtOut = "jpeg"
	}
	w, h := spec.Width, spec.Height
	if w == 0 {
		w = 1000
	}
	if h == 0 {
		h = 800
	}
	data := []byte("img-" + spec.Name)
	return domain.EncodedVariant{
		Name:      spec.Name,
		Format:    fmtOut,
		Width:     w,
		Height:    h,
		Data:      data,
		SizeBytes: len(data),
	}, nil
}

func (p *stubProcessor) Ready(context.Context) error { return p.readyErr }

type stubUploader struct {
	uploadErr error
}

func (u *stubUploader) Upload(context.Context, domain.UploadObject) error { return u.uploadErr }
func (u *stubUploader) DeleteBatch(context.Context, string, []string) error {
	return nil
}

func TestHealthAndReadyz(t *testing.T) {
	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth:   config.AuthConfig{Mode: domain.AuthModeNone},
			Output: config.OutputConfig{Mode: domain.OutputModeResponse},
		},
		Processor: &stubProcessor{},
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/readyz status = %d, want 200", rec.Code)
	}

	unready := NewRouter(Dependencies{
		Config: config.Config{
			Auth:   config.AuthConfig{Mode: domain.AuthModeNone},
			Output: config.OutputConfig{Mode: domain.OutputModeResponse},
		},
		Processor: &stubProcessor{readyErr: errors.New("vips down")},
	})
	rec = httptest.NewRecorder()
	unready.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz unready status = %d, want 503", rec.Code)
	}
}

func TestFrontendCORS(t *testing.T) {
	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth: config.AuthConfig{
				Mode: domain.AuthModeFrontend,
				Frontend: config.FrontendAuthConfig{
					AllowedOrigins: []string{"https://app.example.com"},
				},
			},
			Output: config.OutputConfig{Mode: domain.OutputModeResponse},
		},
		Processor: &stubProcessor{},
	})

	t.Run("allowed origin preflight succeeds", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/v1/images", nil)
		req.Header.Set("Origin", "https://app.example.com")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Fatalf("ACAO = %q, want https://app.example.com", got)
		}
	})

	t.Run("disallowed origin blocked on API route", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/presets", nil)
		req.Header.Set("Origin", "https://evil.example.com")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})
}

func TestListPresets(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	secret := "test-super-secret-signing-key-32chars"
	proc := &stubProcessor{}
	uploader := &stubUploader{}

	t.Run("list presets in storage mode with signed jwt", func(t *testing.T) {
		h := NewRouter(Dependencies{
			Config: config.Config{
				Auth: config.AuthConfig{
					Mode: domain.AuthModeFrontend,
					Frontend: config.FrontendAuthConfig{
						AllowedOrigins:     []string{"https://app.example.com"},
						RequireSignedToken: true,
						SigningSecret:      secret,
					},
				},
				Output: config.OutputConfig{
					Mode: domain.OutputModeStorage,
					Storage: config.StorageConfig{
						Bucket: "media-assets",
						Prefix: "uploads",
					},
				},
				AllowDynamicVariants: false,
				Presets: map[string]domain.PresetConfig{
					"avatar": {
						Variants: []domain.VariantSpec{{Name: "sm", Width: 200, Format: "webp"}},
					},
				},
			},
			Processor: proc,
			Pipeline:  pipeline.New(proc, uploader),
			Now:       func() time.Time { return now },
		})

		token := signTestJWT(t, "HS256", JWTClaims{
			Sub:        "user-42",
			Exp:        now.Add(5 * time.Minute).Unix(),
			PathPrefix: "users/42",
		}, secret)

		// GET /v1/presets
		req := httptest.NewRequest(http.MethodGet, "/v1/presets", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /v1/presets status = %d, want 200", rec.Code)
		}
		var presetResp listPresetsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &presetResp); err != nil {
			t.Fatalf("decode presets: %v", err)
		}
		if presetResp.OutputMode != domain.OutputModeStorage || presetResp.AllowDynamicVariants {
			t.Fatalf("unexpected presets response: %+v", presetResp)
		}
	})
}

func TestBackendAPIKeyAuth(t *testing.T) {
	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth: config.AuthConfig{
				Mode: domain.AuthModeBackend,
				Backend: config.BackendAuthConfig{
					APIKeys: []string{"primary-secret-key-32chars-xxxxx", "secondary-secret-key-32chars-xxx"},
				},
			},
			Output: config.OutputConfig{Mode: domain.OutputModeResponse},
		},
		Processor: &stubProcessor{},
	})

	t.Run("missing bearer token returns 401", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/presets", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("wrong bearer token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/presets", nil)
		req.Header.Set("Authorization", "Bearer wrong-key")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("valid primary or secondary key returns 200", func(t *testing.T) {
		for _, key := range []string{"primary-secret-key-32chars-xxxxx", "secondary-secret-key-32chars-xxx"} {
			req := httptest.NewRequest(http.MethodGet, "/v1/presets", nil)
			req.Header.Set("Authorization", "Bearer "+key)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("key %q status = %d, want 200", key, rec.Code)
			}
		}
	})
}
