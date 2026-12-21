package config_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/franciscopossetto/img-delivery-service/internal/config"
	"github.com/franciscopossetto/img-delivery-service/internal/domain"
)

const testYAML = `
apps:
  app-a:
    api_key_hashes:
      - "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
    storage:
      bucket: "media-assets"
      prefix: "app-a"
      public_base_url: "https://cdn.example.com"
    rate_limit:
      requests_per_minute: 30
      burst: 10
    presets:
      cover:
        keep_original: false
        variants:
          - name: "thumb"
            width: 400
            height: 300
            fit: "cover"
            gravity: "smart"
            format: "webp"
            quality: 80
`

func TestParseStore(t *testing.T) {
	validHash := sha256.Sum256([]byte("hello"))
	b64YAML := base64.StdEncoding.EncodeToString([]byte(testYAML))

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "valid yaml", input: testYAML},
		{name: "valid base64 yaml", input: b64YAML},
		{name: "empty", input: "", wantErr: true},
		{name: "bad hash", input: `
apps:
  app-a:
    api_key_hashes: ["not-hex"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "webp" }] }
`, wantErr: true},
		{name: "too many variants", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p:
        variants:
          - { name: "v1", width: 10, format: "webp" }
          - { name: "v2", width: 10, format: "webp" }
          - { name: "v3", width: 10, format: "webp" }
          - { name: "v4", width: 10, format: "webp" }
          - { name: "v5", width: 10, format: "webp" }
          - { name: "v6", width: 10, format: "webp" }
          - { name: "v7", width: 10, format: "webp" }
          - { name: "v8", width: 10, format: "webp" }
          - { name: "v9", width: 10, format: "webp" }
`, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, err := config.ParseStore([]byte(tc.input))
			if tc.wantErr {
				if !errors.Is(err, domain.ErrInvalidConfig) {
					t.Fatalf("expected ErrInvalidConfig, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			app, ok := store.ResolveAppByKeyHash(validHash)
			if !ok || app.ID != "app-a" {
				t.Fatalf("expected app-a, got ok=%v id=%q", ok, app.ID)
			}
			preset, ok := store.GetPreset("app-a", "cover")
			if !ok || len(preset.Variants) != 1 {
				t.Fatalf("expected cover preset with 1 variant, got ok=%v", ok)
			}
		})
	}
}
