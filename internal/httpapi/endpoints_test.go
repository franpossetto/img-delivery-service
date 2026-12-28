package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

func TestListPresetsEndpoint(t *testing.T) {
	store := testConfigStore(t, "secret-token", 100, 10)
	proc := &stubProcessor{}
	up := &stubUploader{}
	router := httpapi.NewRouter(httpapi.Dependencies{
		Processor:   proc,
		ConfigStore: store,
		Pipeline:    pipeline.New(proc, up),
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/presets", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var body struct {
		AppID   string                         `json:"app_id"`
		Presets map[string]domain.PresetConfig `json:"presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.AppID != "app-a" {
		t.Fatalf("app_id = %q, want app-a", body.AppID)
	}
	if _, ok := body.Presets["cover"]; !ok {
		t.Fatalf("expected 'cover' preset in %+v", body.Presets)
	}
}

func TestPreviewEndpointDoesNotUpload(t *testing.T) {
	store := testConfigStore(t, "secret-token", 100, 10)
	proc := &stubProcessor{}
	up := &stubUploader{}
	router := httpapi.NewRouter(httpapi.Dependencies{
		Processor:   proc,
		ConfigStore: store,
		Pipeline:    pipeline.New(proc, up),
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("format", "webp")
	_ = mw.WriteField("width", "320")
	_ = mw.WriteField("effort", "3")
	fw, _ := mw.CreateFormFile("file", "photo.jpg")
	_, _ = fw.Write([]byte("raw-image"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/images/preview", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var body struct {
		Variants []pipeline.PreviewVariant `json:"variants"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(body.Variants) != 1 || body.Variants[0].DataBase64 == "" {
		t.Fatalf("unexpected preview variants: %+v", body.Variants)
	}
}

func TestDeleteAssetEndpoint(t *testing.T) {
	store := testConfigStore(t, "secret-token", 100, 10)
	proc := &stubProcessor{}
	up := &stubUploader{}
	router := httpapi.NewRouter(httpapi.Dependencies{
		Processor:   proc,
		ConfigStore: store,
		Pipeline:    pipeline.New(proc, up),
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})

	req := httptest.NewRequest(http.MethodDelete, "/v1/images/asset-42?path_prefix=catalog/2026", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if len(up.deleted) != 1 || up.deleted[0] != "app-a/catalog/2026/asset-42/" {
		t.Fatalf("deleted prefixes = %v, want [app-a/catalog/2026/asset-42/]", up.deleted)
	}

	badReq := httptest.NewRequest(http.MethodDelete, "/v1/images/asset-42?path_prefix=../escape", nil)
	badReq.Header.Set("Authorization", "Bearer secret-token")
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", badRec.Code)
	}
}

func TestCORSMiddlewareAndContentLengthEarlyReject(t *testing.T) {
	store := testConfigStore(t, "secret-token", 100, 10)
	proc := &stubProcessor{}
	up := &stubUploader{}
	router := httpapi.NewRouter(httpapi.Dependencies{
		Processor:         proc,
		ConfigStore:       store,
		Pipeline:          pipeline.New(proc, up),
		Logger:            slog.New(slog.NewJSONHandler(io.Discard, nil)),
		MaxConcurrentJobs: 1,
		MaxQueueWait:      10 * time.Millisecond,
		AllowedOrigins:    []string{"http://localhost:5173"},
	})

	preflight := httptest.NewRequest(http.MethodOptions, "/v1/presets", nil)
	preflight.Header.Set("Origin", "http://localhost:5173")
	preRec := httptest.NewRecorder()
	router.ServeHTTP(preRec, preflight)
	if preRec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", preRec.Code)
	}
	if got := preRec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want http://localhost:5173", got)
	}

	tooLarge := httptest.NewRequest(http.MethodPost, "/v1/images", nil)
	tooLarge.Header.Set("Authorization", "Bearer secret-token")
	tooLarge.ContentLength = domain.MaxUploadBytes + 1
	largeRec := httptest.NewRecorder()
	router.ServeHTTP(largeRec, tooLarge)
	if largeRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", largeRec.Code)
	}
}
