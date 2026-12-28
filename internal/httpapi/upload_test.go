package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

type stubProcessor struct {
	probeErr     error
	transformErr error
	delay        time.Duration
}

func (s *stubProcessor) Probe(ctx context.Context, _ []byte) (domain.ImageMeta, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return domain.ImageMeta{}, ctx.Err()
		}
	}
	if s.probeErr != nil {
		return domain.ImageMeta{}, s.probeErr
	}
	return domain.ImageMeta{Format: "jpeg", Width: 800, Height: 600}, nil
}

func (s *stubProcessor) Transform(_ context.Context, _ []byte, _ domain.ImageMeta, spec domain.VariantSpec) (domain.EncodedVariant, error) {
	if s.transformErr != nil {
		return domain.EncodedVariant{}, s.transformErr
	}
	return domain.EncodedVariant{
		Name:      spec.Name,
		Format:    spec.Format,
		Width:     spec.Width,
		Height:    spec.Height,
		Data:      []byte("out-" + spec.Name),
		SizeBytes: len("out-" + spec.Name),
	}, nil
}

func (s *stubProcessor) Ready(context.Context) error { return nil }

type stubUploader struct {
	mu       sync.Mutex
	uploadFn func(domain.UploadObject) error
	deleted  []string
}

func (s *stubUploader) Upload(_ context.Context, obj domain.UploadObject) error {
	if s.uploadFn != nil {
		return s.uploadFn(obj)
	}
	return nil
}

func (s *stubUploader) DeleteBatch(_ context.Context, _ string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, keys...)
	return nil
}

func (s *stubUploader) DeletePrefix(_ context.Context, _ string, prefix string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, prefix)
	return 0, nil
}

func testConfigStore(t *testing.T, token string, rpm, burst int) *config.Store {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	hashHex := hex.EncodeToString(sum[:])

	yamlCfg := `
apps:
  app-a:
    api_key_hashes:
      - "` + hashHex + `"
    storage:
      bucket: "media-assets"
      prefix: "app-a"
      public_base_url: "https://cdn.example.com"
    rate_limit:
      requests_per_minute: ` + itoa(rpm) + `
      burst: ` + itoa(burst) + `
    presets:
      cover:
        variants:
          - name: "thumb"
            width: 400
            height: 300
            fit: "cover"
            format: "webp"
            quality: 80
`
	store, err := config.ParseStore([]byte(yamlCfg))
	if err != nil {
		t.Fatalf("ParseStore: %v", err)
	}
	return store
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func makeMultipartReq(t *testing.T, fields map[string]string, fileContent []byte) (*http.Request, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("WriteField(%s): %v", k, err)
		}
	}
	if fileContent != nil {
		fw, err := w.CreateFormFile("file", "sample.jpg")
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := fw.Write(fileContent); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/images", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req, w.FormDataContentType()
}

func TestUploadEndpointScenarios(t *testing.T) {
	const validToken = "img_live_test_token_123"
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	tests := []struct {
		name       string
		token      string
		fields     map[string]string
		file       []byte
		proc       *stubProcessor
		store      *stubUploader
		wantStatus int
		wantCode   string
	}{
		{
			name:       "unauthorized missing token",
			token:      "",
			fields:     map[string]string{"preset": "cover"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "unauthorized wrong token",
			token:      "wrong-token",
			fields:     map[string]string{"preset": "cover"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "preset not found",
			token:      validToken,
			fields:     map[string]string{"preset": "unknown"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusNotFound,
			wantCode:   "PRESET_NOT_FOUND",
		},
		{
			name:       "invalid path_prefix traversal",
			token:      validToken,
			fields:     map[string]string{"preset": "cover", "path_prefix": "catalog/../secret"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "BAD_REQUEST",
		},
		{
			name:       "invalid asset_id",
			token:      validToken,
			fields:     map[string]string{"preset": "cover", "asset_id": "bad/id"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "BAD_REQUEST",
		},
		{
			name:       "unsupported media type",
			token:      validToken,
			fields:     map[string]string{"preset": "cover"},
			file:       []byte("not-an-image"),
			proc:       &stubProcessor{probeErr: domain.ErrUnsupportedMediaType},
			store:      &stubUploader{},
			wantStatus: http.StatusUnsupportedMediaType,
			wantCode:   "UNSUPPORTED_MEDIA_TYPE",
		},
		{
			name:       "unprocessable image",
			token:      validToken,
			fields:     map[string]string{"preset": "cover"},
			file:       []byte("bomb"),
			proc:       &stubProcessor{probeErr: domain.ErrUnprocessableImage},
			store:      &stubUploader{},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "UNPROCESSABLE_IMAGE",
		},
		{
			name:   "storage upload failed",
			token:  validToken,
			fields: map[string]string{"preset": "cover"},
			file:   []byte("img"),
			proc:   &stubProcessor{},
			store: &stubUploader{
				uploadFn: func(domain.UploadObject) error { return errors.New("s3 down") },
			},
			wantStatus: http.StatusBadGateway,
			wantCode:   "STORAGE_UPLOAD_FAILED",
		},
		{
			name:       "success with path_prefix and asset_id",
			token:      validToken,
			fields:     map[string]string{"preset": "cover", "path_prefix": "catalog/42", "asset_id": "item-1"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusOK,
		},
		{
			name:       "success with dynamic single variant params",
			token:      validToken,
			fields:     map[string]string{"name": "thumb", "format": "webp", "width": "800", "height": "600", "fit": "cover", "quality": "85", "asset_id": "item-1", "path_prefix": "catalog/42"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusOK,
		},
		{
			name:       "success with dynamic variants json",
			token:      validToken,
			fields:     map[string]string{"variants": `[{"name":"thumb","width":400,"height":300,"format":"webp"}]`, "asset_id": "item-1", "path_prefix": "catalog/42"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusOK,
		},
		{
			name:       "bad request combining preset and dynamic format",
			token:      validToken,
			fields:     map[string]string{"preset": "cover", "format": "webp"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "BAD_REQUEST",
		},
		{
			name:       "bad request invalid dynamic format",
			token:      validToken,
			fields:     map[string]string{"format": "bmp"},
			file:       []byte("img"),
			proc:       &stubProcessor{},
			store:      &stubUploader{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "BAD_REQUEST",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfgStore := testConfigStore(t, validToken, 600, 100)
			pipe := pipeline.New(tc.proc, tc.store)
			router := httpapi.NewRouter(httpapi.Dependencies{
				Processor:   tc.proc,
				ConfigStore: cfgStore,
				Pipeline:    pipe,
				Logger:      logger,
			})

			req, _ := makeMultipartReq(t, tc.fields, tc.file)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			req.Header.Set("X-Request-ID", "req-test-1")

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if rec.Header().Get("X-Request-ID") != "req-test-1" {
				t.Fatalf("X-Request-ID = %q, want req-test-1", rec.Header().Get("X-Request-ID"))
			}

			if tc.wantCode != "" {
				var errResp struct {
					Error struct {
						Code      string `json:"code"`
						RequestID string `json:"request_id"`
					} `json:"error"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
					t.Fatalf("decode error json: %v", err)
				}
				if errResp.Error.Code != tc.wantCode {
					t.Fatalf("error.code = %q, want %q", errResp.Error.Code, tc.wantCode)
				}
			} else {
				var okResp struct {
					RequestID string                     `json:"request_id"`
					AppID     string                     `json:"app_id"`
					AssetID   string                     `json:"asset_id"`
					Variants  []pipeline.UploadedVariant `json:"variants"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&okResp); err != nil {
					t.Fatalf("decode ok json: %v", err)
				}
				if okResp.AppID != "app-a" || okResp.AssetID != "item-1" || len(okResp.Variants) != 1 {
					t.Fatalf("unexpected ok response: %+v", okResp)
				}
				wantKey := "app-a/catalog/42/item-1/thumb.webp"
				if okResp.Variants[0].Key != wantKey {
					t.Fatalf("variant key = %q, want %q", okResp.Variants[0].Key, wantKey)
				}
			}
		})
	}
}

func TestRateLimitAndSemaphoreBackpressure(t *testing.T) {
	const validToken = "img_live_rate_token"
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	t.Run("rate limit returns 429", func(t *testing.T) {
		cfgStore := testConfigStore(t, validToken, 1, 1)
		proc := &stubProcessor{}
		router := httpapi.NewRouter(httpapi.Dependencies{
			Processor:   proc,
			ConfigStore: cfgStore,
			Pipeline:    pipeline.New(proc, &stubUploader{}),
			Logger:      logger,
		})

		req1, _ := makeMultipartReq(t, map[string]string{"preset": "cover"}, []byte("img"))
		req1.Header.Set("Authorization", "Bearer "+validToken)
		rec1 := httptest.NewRecorder()
		router.ServeHTTP(rec1, req1)
		if rec1.Code != http.StatusOK {
			t.Fatalf("first status = %d, want 200", rec1.Code)
		}

		req2, _ := makeMultipartReq(t, map[string]string{"preset": "cover"}, []byte("img"))
		req2.Header.Set("Authorization", "Bearer "+validToken)
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusTooManyRequests {
			t.Fatalf("second status = %d, want 429", rec2.Code)
		}
		if rec2.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429")
		}
	})

	t.Run("semaphore full returns 503", func(t *testing.T) {
		cfgStore := testConfigStore(t, validToken, 600, 100)
		proc := &stubProcessor{delay: 150 * time.Millisecond}
		router := httpapi.NewRouter(httpapi.Dependencies{
			Processor:         proc,
			ConfigStore:       cfgStore,
			Pipeline:          pipeline.New(proc, &stubUploader{}),
			Logger:            logger,
			MaxConcurrentJobs: 1,
			MaxQueueWait:      20 * time.Millisecond,
		})

		done := make(chan int, 1)
		go func() {
			req1, _ := makeMultipartReq(t, map[string]string{"preset": "cover"}, []byte("img"))
			req1.Header.Set("Authorization", "Bearer "+validToken)
			rec1 := httptest.NewRecorder()
			router.ServeHTTP(rec1, req1)
			done <- rec1.Code
		}()

		time.Sleep(20 * time.Millisecond)

		req2, _ := makeMultipartReq(t, map[string]string{"preset": "cover"}, []byte("img"))
		req2.Header.Set("Authorization", "Bearer "+validToken)
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)

		if rec2.Code != http.StatusServiceUnavailable {
			t.Fatalf("second status = %d, want 503", rec2.Code)
		}
		if rec2.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 503")
		}
		if firstCode := <-done; firstCode != http.StatusOK {
			t.Fatalf("first status = %d, want 200", firstCode)
		}
	})
}
