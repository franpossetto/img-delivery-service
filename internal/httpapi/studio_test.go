package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStudioRoutesDisabled(t *testing.T) {
	disabled := NewRouter(Dependencies{StudioEnabled: false})
	req := httptest.NewRequest(http.MethodGet, "/studio/", nil)
	rec := httptest.NewRecorder()
	disabled.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when studio disabled, got %d", rec.Code)
	}
}

func TestAdminMetricsEndpoint(t *testing.T) {
	srv := &Server{adminToken: "secret-admin"}
	srv.recordMetric(RequestMetric{RequestID: "r1", AppID: "app-a", Status: 200, BytesIn: 1000, BytesOut: 400})
	srv.recordMetric(RequestMetric{RequestID: "r2", AppID: "app-b", Status: 200, BytesIn: 2000, BytesOut: 800})

	mux := http.NewServeMux()
	srv.registerAdminRoutes(mux)

	reqUnauth := httptest.NewRequest(http.MethodGet, "/v1/admin/metrics", nil)
	recUnauth := httptest.NewRecorder()
	mux.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", recUnauth.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/admin/metrics?app_id=app-a", nil)
	req.Header.Set("Authorization", "Bearer secret-admin")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Metrics []RequestMetric `json:"metrics"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Metrics) != 1 || body.Metrics[0].RequestID != "r1" {
		t.Fatalf("unexpected filtered metrics: %+v", body.Metrics)
	}

	reqSample := httptest.NewRequest(http.MethodPost, "/v1/images?foo=bar", nil)
	reqSample.Header.Set("Authorization", "Bearer super-secret-key")
	reqSample.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	srv.logHTTPRequest(reqSample, RequestMetric{
		RequestID:    "r3",
		AppID:        "app-a",
		Status:       http.StatusUnprocessableEntity,
		ErrorCode:    "UNPROCESSABLE_IMAGE",
		ErrorMessage: "Corrupt image",
	})
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/v1/admin/metrics?app_id=app-a", nil)
	req3.Header.Set("Authorization", "Bearer secret-admin")
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec3.Code)
	}
	var body3 struct {
		Metrics []RequestMetric `json:"metrics"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &body3); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body3.Metrics) != 2 || body3.Metrics[0].Endpoint != "/v1/images" || body3.Metrics[0].Method != http.MethodPost {
		t.Fatalf("expected endpoint/method in latest metric: %+v", body3.Metrics)
	}
	if body3.Metrics[0].RequestHeaders["Authorization"] != "Bearer [REDACTED]" {
		t.Fatalf("expected redacted Authorization header, got %q", body3.Metrics[0].RequestHeaders["Authorization"])
	}
}
