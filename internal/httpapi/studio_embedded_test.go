//go:build studio

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStudioEmbeddedRoutes(t *testing.T) {
	enabled := NewRouter(Dependencies{StudioEnabled: true})

	reqDirect := httptest.NewRequest(http.MethodGet, "/studio", nil)
	recDirect := httptest.NewRecorder()
	enabled.ServeHTTP(recDirect, reqDirect)
	if recDirect.Code != http.StatusPermanentRedirect {
		t.Fatalf("expected 308 on /studio, got %d", recDirect.Code)
	}
	if loc := recDirect.Header().Get("Location"); loc != "/studio/" {
		t.Fatalf("expected Location /studio/, got %q", loc)
	}

	for _, target := range []string{"/studio/", "/studio/index.html", "/studio/playground"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		enabled.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d", target, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Img Studio") {
			t.Fatalf("expected embedded Img Studio HTML on %s, got %q", target, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("expected Cache-Control: no-cache on %s, got %q", target, cc)
		}
	}
}
