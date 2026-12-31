package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

func buildMultipartRequest(t *testing.T, fields map[string]string, fileData []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %q: %v", k, err)
		}
	}
	if fileData != nil {
		fw, err := mw.CreateFormFile("file", "photo.jpg")
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/images", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestProcessImageResponseMode(t *testing.T) {
	proc := &stubProcessor{}
	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth:                 config.AuthConfig{Mode: domain.AuthModeNone},
			Output:               config.OutputConfig{Mode: domain.OutputModeResponse},
			AllowDynamicVariants: true,
			Presets: map[string]domain.PresetConfig{
				"default": {
					Variants: []domain.VariantSpec{
						{Name: "thumb", Width: 400, Height: 400, Fit: "cover", Format: "webp", Quality: 80},
						{Name: "large", Width: 1200, Format: "avif", Quality: 75},
					},
				},
			},
		},
		Processor: proc,
		Pipeline:  pipeline.New(proc, nil),
	})

	t.Run("preset returns JSON with base64 variants", func(t *testing.T) {
		req := buildMultipartRequest(t, map[string]string{"preset": "default"}, []byte("jpeg-bytes"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		var resp inlineResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.Mode != domain.OutputModeResponse || len(resp.Variants) != 2 {
			t.Fatalf("unexpected response: %+v", resp)
		}
		decoded, err := base64.StdEncoding.DecodeString(resp.Variants[0].DataBase64)
		if err != nil || string(decoded) != "img-thumb" {
			t.Fatalf("decoded variant[0] = %q (err=%v), want img-thumb", string(decoded), err)
		}
	})

	t.Run("single dynamic variant with Accept image/* returns raw binary", func(t *testing.T) {
		req := buildMultipartRequest(t, map[string]string{
			"format": "webp",
			"width":  "600",
			"name":   "card",
		}, []byte("jpeg-bytes"))
		req.Header.Set("Accept", "image/*")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/webp" {
			t.Fatalf("Content-Type = %q, want image/webp", ct)
		}
		if rec.Header().Get("X-Image-Width") != "600" || rec.Header().Get("X-Image-Format") != "webp" {
			t.Fatalf("unexpected image headers: width=%q format=%q", rec.Header().Get("X-Image-Width"), rec.Header().Get("X-Image-Format"))
		}
		if rec.Body.String() != "img-card" {
			t.Fatalf("body = %q, want img-card", rec.Body.String())
		}
	})
}

func TestProcessImageStorageMode(t *testing.T) {
	proc := &stubProcessor{}
	uploader := &stubUploader{}
	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth: config.AuthConfig{Mode: domain.AuthModeNone},
			Output: config.OutputConfig{
				Mode: domain.OutputModeStorage,
				Storage: config.StorageConfig{
					Bucket:        "media-assets",
					Prefix:        "uploads",
					PublicBaseURL: "https://cdn.example.com",
				},
			},
			AllowDynamicVariants: true,
			Presets: map[string]domain.PresetConfig{
				"default": {
					Variants: []domain.VariantSpec{
						{Name: "thumb", Width: 400, Format: "webp"},
					},
				},
			},
		},
		Processor: proc,
		Pipeline:  pipeline.New(proc, uploader),
	})

	req := buildMultipartRequest(t, map[string]string{
		"preset":      "default",
		"asset_id":    "photo-1",
		"path_prefix": "posts/9",
	}, []byte("jpeg-bytes"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var resp storageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Mode != domain.OutputModeStorage || resp.AssetID != "photo-1" || len(resp.Variants) != 1 {
		t.Fatalf("unexpected storage response: %+v", resp)
	}
	wantKey := "uploads/posts/9/photo-1/thumb.webp"
	if resp.Variants[0].Key != wantKey || resp.Variants[0].URL != "https://cdn.example.com/"+wantKey {
		t.Fatalf("unexpected variant: %+v", resp.Variants[0])
	}
}

func TestProcessImageFrontendJWTAndRestrictions(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	secret := "test-super-secret-signing-key-32chars"
	proc := &stubProcessor{}

	h := NewRouter(Dependencies{
		Config: config.Config{
			Auth: config.AuthConfig{
				Mode: domain.AuthModeFrontend,
				Frontend: config.FrontendAuthConfig{
					AllowedOrigins:     []string{"https://app.example.com"},
					RequireSignedToken: true,
					Issuer:             "https://proj.supabase.co/auth/v1",
					SigningSecret:      secret,
				},
				RateLimit: config.RateLimitConfig{
					RequestsPerMinute: 60,
					Burst:             1,
				},
			},
			Output:               config.OutputConfig{Mode: domain.OutputModeResponse},
			AllowDynamicVariants: false,
			Presets: map[string]domain.PresetConfig{
				"avatar": {
					Variants: []domain.VariantSpec{{Name: "sm", Width: 256, Format: "webp"}},
				},
			},
		},
		Processor: proc,
		Pipeline:  pipeline.New(proc, nil),
		Now:       func() time.Time { return now },
	})

	t.Run("missing token returns 401", func(t *testing.T) {
		req := buildMultipartRequest(t, map[string]string{"preset": "avatar"}, []byte("jpeg"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("valid token with preset claim succeeds and enforces rate limit per sub", func(t *testing.T) {
		token := signTestJWT(t, "HS256", JWTClaims{
			Sub:    "user-1",
			Iss:    "https://proj.supabase.co/auth/v1",
			Exp:    now.Add(5 * time.Minute).Unix(),
			Preset: "avatar",
		}, secret)

		// First request succeeds and inherits preset from JWT.
		req := buildMultipartRequest(t, nil, []byte("jpeg"))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("first status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		// Second immediate request exceeds burst=1 for sub:user-1.
		req2 := buildMultipartRequest(t, nil, []byte("jpeg"))
		req2.Header.Set("Authorization", "Bearer "+token)
		rec2 := httptest.NewRecorder()
		h.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusTooManyRequests {
			t.Fatalf("second status = %d, want 429", rec2.Code)
		}
	})

	t.Run("dynamic variants rejected when disabled", func(t *testing.T) {
		token := signTestJWT(t, "HS256", JWTClaims{
			Sub: "user-2",
			Iss: "https://proj.supabase.co/auth/v1",
			Exp: now.Add(5 * time.Minute).Unix(),
		}, secret)

		req := buildMultipartRequest(t, map[string]string{"format": "webp"}, []byte("jpeg"))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestProcessImageCapacityAndPayloadLimits(t *testing.T) {
	block := make(chan struct{})
	proc := &stubProcessor{blockCh: block}
	h := NewRouter(Dependencies{
		Config: config.Config{
			Runtime: config.RuntimeConfig{
				MaxConcurrentJobs: 1,
				MaxQueueWait:      25 * time.Millisecond,
			},
			Auth:                 config.AuthConfig{Mode: domain.AuthModeNone},
			Output:               config.OutputConfig{Mode: domain.OutputModeResponse},
			AllowDynamicVariants: true,
		},
		Processor: proc,
		Pipeline:  pipeline.New(proc, nil),
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		req := buildMultipartRequest(t, map[string]string{"format": "webp"}, []byte("jpeg"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}()

	time.Sleep(10 * time.Millisecond)

	req2 := buildMultipartRequest(t, map[string]string{"format": "webp"}, []byte("jpeg"))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	close(block)
	<-done

	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("overloaded status = %d, want 503", rec2.Code)
	}
	if rec2.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After = %q, want 1", rec2.Header().Get("Retry-After"))
	}

	// Oversized Content-Length rejected before reading body.
	bigReq := httptest.NewRequest(http.MethodPost, "/v1/images", nil)
	bigReq.ContentLength = domain.MaxUploadBytes + 1
	bigRec := httptest.NewRecorder()
	h.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d, want 413", bigRec.Code)
	}
}
