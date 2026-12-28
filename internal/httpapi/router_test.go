package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
)

type mockProcessor struct {
	readyErr error
}

func (m mockProcessor) Probe(context.Context, []byte) (domain.ImageMeta, error) {
	return domain.ImageMeta{}, domain.ErrNotImplemented
}

func (m mockProcessor) Transform(context.Context, []byte, domain.ImageMeta, domain.VariantSpec) (domain.EncodedVariant, error) {
	return domain.EncodedVariant{}, domain.ErrNotImplemented
}

func (m mockProcessor) Ready(context.Context) error {
	return m.readyErr
}

func TestHealthAndReadyProbes(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	tests := []struct {
		name       string
		method     string
		path       string
		proc       domain.ImageProcessor
		wantStatus int
		wantField  string
	}{
		{
			name:       "healthz ok",
			method:     http.MethodGet,
			path:       "/healthz",
			proc:       mockProcessor{},
			wantStatus: http.StatusOK,
			wantField:  "ok",
		},
		{
			name:       "readyz ok",
			method:     http.MethodGet,
			path:       "/readyz",
			proc:       mockProcessor{},
			wantStatus: http.StatusOK,
			wantField:  "ready",
		},
		{
			name:       "readyz unavailable",
			method:     http.MethodGet,
			path:       "/readyz",
			proc:       mockProcessor{readyErr: errors.New("vips down")},
			wantStatus: http.StatusServiceUnavailable,
			wantField:  "not_ready",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()

			httpapi.NewRouter(httpapi.Dependencies{
				Processor: tc.proc,
				Logger:    logger,
			}).ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			var body map[string]string
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode json: %v", err)
			}
			if body["status"] != tc.wantField {
				t.Fatalf("body status = %q, want %q", body["status"], tc.wantField)
			}
		})
	}
}
