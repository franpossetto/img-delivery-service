package config_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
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
		{name: "invalid app id", input: `
apps:
  "../bad":
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "webp" }] }
`, wantErr: true},
		{name: "invalid storage prefix", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a/../escape" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "webp" }] }
`, wantErr: true},
		{name: "duplicate api key hash", input: `
apps:
  app-a:
    api_key_hashes:
      - "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
      - "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "webp" }] }
`, wantErr: true},
		{name: "invalid variant format", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "tiff" }] }
`, wantErr: true},
		{name: "invalid variant fit", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, fit: "stretch", format: "webp" }] }
`, wantErr: true},
		{name: "negative dimensions", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: -10, format: "webp" }] }
`, wantErr: true},
		{name: "quality out of range", input: `
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
    presets:
      p: { variants: [{ name: "v", width: 100, format: "webp", quality: 101 }] }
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

func TestParseStoreWithoutPresets(t *testing.T) {
	store, err := config.ParseStore([]byte(`
apps:
  app-a:
    api_key_hashes: ["2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"]
    storage: { bucket: "b", prefix: "app-a" }
`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := store.GetPreset("app-a", "cover"); ok {
		t.Fatal("expected no cover preset")
	}
}

func TestLoadRuntimeFromEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("LOG_LEVEL", "DEBUG")
	t.Setenv("VIPS_CONCURRENCY", "4")
	t.Setenv("MAX_CONCURRENT_JOBS", "2")
	t.Setenv("MAX_QUEUE_WAIT", "3s")

	cfg, err := config.LoadRuntimeFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "9090" || cfg.LogLevel != "debug" || cfg.VipsConcurrency != 4 || cfg.MaxConcurrentJobs != 2 || cfg.MaxQueueWait != 3*time.Second {
		t.Fatalf("unexpected runtime config: %+v", cfg)
	}

	t.Setenv("MAX_CONCURRENT_JOBS", "0")
	if _, err := config.LoadRuntimeFromEnv(); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for non-positive MAX_CONCURRENT_JOBS, got %v", err)
	}
}

func TestLoadStoreFromEnv(t *testing.T) {
	t.Setenv("APP_CONFIG", "")
	if _, err := config.LoadStoreFromEnv(); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty APP_CONFIG, got %v", err)
	}

	t.Setenv("APP_CONFIG", testYAML)
	store, err := config.LoadStoreFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := store.GetPreset("app-a", "cover"); !ok {
		t.Fatal("expected app-a cover preset")
	}
}

func TestValidateEffortAndAllowedOrigins(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	valid := []domain.VariantSpec{
		{Name: "avif_fast", Format: "avif", Effort: intPtr(6)},
		{Name: "webp_fast", Format: "webp", Effort: intPtr(4)},
		{Name: "png_fast", Format: "png", Effort: intPtr(5)},
	}
	if err := config.ValidateDynamicVariants(valid); err != nil {
		t.Fatalf("unexpected error for valid efforts: %v", err)
	}

	invalid := [][]domain.VariantSpec{
		{{Name: "bad_avif", Format: "avif", Effort: intPtr(10)}},
		{{Name: "bad_webp", Format: "webp", Effort: intPtr(7)}},
		{{Name: "bad_png", Format: "png", Effort: intPtr(0)}},
		{{Name: "bad_jpeg", Format: "jpeg", Effort: intPtr(3)}},
	}
	for _, tc := range invalid {
		if err := config.ValidateDynamicVariants(tc); err == nil {
			t.Fatalf("expected error for %+v", tc)
		}
	}

	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173, https://studio.example.com ")
	rt, err := config.LoadRuntimeFromEnv()
	if err != nil {
		t.Fatalf("LoadRuntimeFromEnv: %v", err)
	}
	if len(rt.AllowedOrigins) != 2 || rt.AllowedOrigins[0] != "http://localhost:5173" || rt.AllowedOrigins[1] != "https://studio.example.com" {
		t.Fatalf("AllowedOrigins = %v", rt.AllowedOrigins)
	}
}
