//go:build !studio

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStudioHeadlessBuildReturns404WithoutPanic(t *testing.T) {
	router := NewRouter(Dependencies{StudioEnabled: true})
	for _, path := range []string{"/studio", "/studio/", "/studio/playground"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on %s in headless build, got %d", path, rec.Code)
		}
	}
}
