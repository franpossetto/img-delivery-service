package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/config/sqlite"
	"github.com/franpossetto/img-delivery-service/internal/crypto"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
)

func TestAdminAPIWorkflow(t *testing.T) {
	cipher, err := crypto.NewCipher(bytes.Repeat([]byte{0x2b}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(":memory:", cipher)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	handler := httpapi.NewRouter(httpapi.Dependencies{
		Processor:   mockProcessor{},
		ConfigStore: store,
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
		AdminToken:  "admin-secret-token",
	})

	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Unauthorized without admin token.
	if rec := do(http.MethodGet, "/v1/admin/connections", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. List providers.
	if rec := do(http.MethodGet, "/v1/admin/providers", "admin-secret-token", ""); rec.Code != http.StatusOK {
		t.Fatalf("providers status = %d, want 200", rec.Code)
	}

	// 3. Test unsaved local connection.
	localRoot := t.TempDir()
	rec := do(http.MethodPost, "/v1/admin/connections/test", "admin-secret-token",
		`{"name":"Local","provider":"local","local_root":`+jsonString(localRoot)+`,"bucket":"assets","dry_write":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test unsaved connection = %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Create connection (+ S3 connection to verify secrets are never returned by GET).
	rec = do(http.MethodPost, "/v1/admin/connections", "admin-secret-token",
		`{"id":"local-1","name":"Local","provider":"local","local_root":`+jsonString(localRoot)+`,"bucket":"assets"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create connection = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodPost, "/v1/admin/connections", "admin-secret-token",
		`{"id":"r2-1","name":"Cloudflare R2","provider":"r2","endpoint":"https://example.r2.cloudflarestorage.com","bucket":"media","access_key_id":"AKIA_NEVER_LEAK","secret_access_key":"SECRET_NEVER_LEAK"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create r2 connection = %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/v1/admin/connections", "admin-secret-token", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list connections = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "AKIA_NEVER_LEAK") || strings.Contains(rec.Body.String(), "SECRET_NEVER_LEAK") {
		t.Fatalf("GET /v1/admin/connections leaked credentials: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"has_credentials":true`) {
		t.Fatalf("expected has_credentials=true in connections list: %s", rec.Body.String())
	}

	// Verify CORS preflight allows PUT for admin mutations.
	optReq := httptest.NewRequest(http.MethodOptions, "/v1/admin/apps/app-a", nil)
	optReq.Header.Set("Origin", "http://localhost:5173")
	optRec := httptest.NewRecorder()
	httpapi.NewRouter(httpapi.Dependencies{
		Processor:      mockProcessor{},
		ConfigStore:    store,
		Logger:         slog.New(slog.NewJSONHandler(io.Discard, nil)),
		AdminToken:     "admin-secret-token",
		AllowedOrigins: []string{"http://localhost:5173"},
	}).ServeHTTP(optRec, optReq)
	if !strings.Contains(optRec.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatalf("CORS Allow-Methods missing PUT: %q", optRec.Header().Get("Access-Control-Allow-Methods"))
	}

	// 5. Create app.
	rec = do(http.MethodPost, "/v1/admin/apps", "admin-secret-token",
		`{"id":"app-a","storage":{"connection_id":"local-1","prefix":"app-a"},"rate_limit":{"requests_per_minute":60,"burst":10}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app = %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Create API key and verify it works against GET /v1/presets.
	rec = do(http.MethodPost, "/v1/admin/apps/app-a/keys", "admin-secret-token", `{"label":"ci"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key = %d: %s", rec.Code, rec.Body.String())
	}
	var keyResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &keyResp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(keyResp.Token, "img_") {
		t.Fatalf("unexpected token format: %q", keyResp.Token)
	}

	// 7. Import presets via YAML and verify via GET /v1/presets with the newly issued app key.
	yamlBody := "presets:\n  thumb:\n    keep_original: false\n    variants:\n      - name: sm\n        width: 300\n        fit: cover\n        format: webp\n        quality: 80\n"
	rec = do(http.MethodPost, "/v1/admin/apps/app-a/presets/import", "admin-secret-token", yamlBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("import presets = %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(http.MethodGet, "/v1/presets", keyResp.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/presets with new key = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"thumb"`) {
		t.Fatalf("expected thumb preset in response: %s", rec.Body.String())
	}

	// 8. Export presets as YAML.
	rec = do(http.MethodGet, "/v1/admin/apps/app-a/presets/export", "admin-secret-token", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "thumb:") {
		t.Fatalf("export presets = %d: %s", rec.Code, rec.Body.String())
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
