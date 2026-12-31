package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func TestParseEnvDefaults(t *testing.T) {
	cfg, err := ParseEnv(mapGetenv(nil), nil)
	if err != nil {
		t.Fatalf("ParseEnv(nil, nil) unexpected error: %v", err)
	}
	if cfg.Auth.Mode != domain.AuthModeNone {
		t.Fatalf("Auth.Mode = %q, want %q", cfg.Auth.Mode, domain.AuthModeNone)
	}
	if cfg.Auth.Frontend.RequireSignedToken {
		t.Fatal("RequireSignedToken = true in none mode, want false")
	}
	if cfg.Auth.RateLimit.RequestsPerMinute != 60 || cfg.Auth.RateLimit.Burst != 15 {
		t.Fatalf("RateLimit = %+v, want rpm=60 burst=15", cfg.Auth.RateLimit)
	}
	if cfg.Output.Mode != domain.OutputModeResponse {
		t.Fatalf("Output.Mode = %q, want %q", cfg.Output.Mode, domain.OutputModeResponse)
	}
	if cfg.Output.Storage.Region != "auto" {
		t.Fatalf("Storage.Region = %q, want auto", cfg.Output.Storage.Region)
	}
	if !cfg.AllowDynamicVariants {
		t.Fatal("AllowDynamicVariants = false, want true by default")
	}
	def, ok := cfg.Presets["default"]
	if !ok {
		t.Fatal("expected built-in 'default' preset when presets.json is absent")
	}
	if len(def.Variants) != 2 {
		t.Fatalf("default preset variants len = %d, want 2", len(def.Variants))
	}
	if cfg.Runtime.Port != "8080" || cfg.Runtime.VipsConcurrency != 2 || cfg.Runtime.MaxConcurrentJobs != 3 || cfg.Runtime.MaxQueueWait != 5*time.Second {
		t.Fatalf("unexpected runtime defaults: %+v", cfg.Runtime)
	}
}

func TestParseEnvModesAndValidation(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		presetsJSON string
		wantErr     bool
		check       func(t *testing.T, cfg Config)
	}{
		{
			name: "frontend mode defaults to require_signed_token=true with supabase jwt and r2 storage",
			env: map[string]string{
				"AUTH_MODE":                 "frontend",
				"AUTH_ALLOWED_ORIGINS":      "https://app.example.com, http://localhost:5173",
				"AUTH_SIGNING_SECRET":       "super-secret-jwt-signing-key-32ch",
				"AUTH_JWT_ISSUER":           "https://xyz.supabase.co/auth/v1",
				"RATE_LIMIT_RPM":            "120",
				"RATE_LIMIT_BURST":          "30",
				"OUTPUT_MODE":               "storage",
				"STORAGE_BUCKET":            "media-assets",
				"STORAGE_PREFIX":            "uploads",
				"STORAGE_PUBLIC_URL":        "https://cdn.example.com",
				"STORAGE_ENDPOINT":          "https://account.r2.cloudflarestorage.com",
				"STORAGE_ACCESS_KEY_ID":     "ak-123",
				"STORAGE_SECRET_ACCESS_KEY": "sk-456",
				"ALLOW_DYNAMIC_VARIANTS":    "false",
			},
			presetsJSON: `{"avatar":{"variants":[{"name":"small","width":256,"height":256,"fit":"cover","gravity":"smart","format":"webp","quality":80}]}}`,
			check: func(t *testing.T, cfg Config) {
				if !cfg.Auth.Frontend.RequireSignedToken {
					t.Fatal("expected RequireSignedToken=true by default in frontend mode")
				}
				if len(cfg.Auth.Frontend.AllowedOrigins) != 2 {
					t.Fatalf("AllowedOrigins = %v, want 2 entries", cfg.Auth.Frontend.AllowedOrigins)
				}
				if cfg.Output.Storage.Bucket != "media-assets" || cfg.Output.Storage.PublicBaseURL != "https://cdn.example.com" {
					t.Fatalf("unexpected storage config: %+v", cfg.Output.Storage)
				}
				if _, hasDefault := cfg.Presets["default"]; hasDefault {
					t.Fatal("explicit presets.json should replace built-in default preset")
				}
				if _, hasAvatar := cfg.Presets["avatar"]; !hasAvatar {
					t.Fatal("expected avatar preset")
				}
			},
		},
		{
			name: "frontend mode explicitly unsigned works without secret",
			env: map[string]string{
				"AUTH_MODE":                 "frontend",
				"AUTH_ALLOWED_ORIGINS":      "https://app.example.com",
				"AUTH_REQUIRE_SIGNED_TOKEN": "false",
			},
			check: func(t *testing.T, cfg Config) {
				if cfg.Auth.Frontend.RequireSignedToken {
					t.Fatal("expected RequireSignedToken=false")
				}
			},
		},
		{
			name: "frontend mode without allowed origins fails",
			env: map[string]string{
				"AUTH_MODE":           "frontend",
				"AUTH_SIGNING_SECRET": "secret",
			},
			wantErr: true,
		},
		{
			name: "backend mode with api keys succeeds",
			env: map[string]string{
				"AUTH_MODE":    "backend",
				"AUTH_API_KEY": "key-primary-32chars-xxxxxxxxxxxx, key-secondary-32chars-xxxxxxxxxx",
			},
			check: func(t *testing.T, cfg Config) {
				if len(cfg.Auth.Backend.APIKeys) != 2 {
					t.Fatalf("APIKeys = %v, want 2 keys", cfg.Auth.Backend.APIKeys)
				}
			},
		},
		{
			name:    "backend mode without api key fails",
			env:     map[string]string{"AUTH_MODE": "backend"},
			wantErr: true,
		},
		{
			name: "frontend mode without signing secret fails by default",
			env: map[string]string{
				"AUTH_MODE":            "frontend",
				"AUTH_ALLOWED_ORIGINS": "https://app.example.com",
			},
			wantErr: true,
		},
		{
			name: "storage mode without bucket fails",
			env: map[string]string{
				"OUTPUT_MODE":               "storage",
				"STORAGE_ACCESS_KEY_ID":     "ak",
				"STORAGE_SECRET_ACCESS_KEY": "sk",
			},
			wantErr: true,
		},
		{
			name: "storage mode without credentials fails",
			env: map[string]string{
				"OUTPUT_MODE":    "storage",
				"STORAGE_BUCKET": "media-assets",
			},
			wantErr: true,
		},
		{
			name: "storage mode with invalid prefix fails",
			env: map[string]string{
				"OUTPUT_MODE":               "storage",
				"STORAGE_BUCKET":            "media-assets",
				"STORAGE_PREFIX":            "../escape",
				"STORAGE_ACCESS_KEY_ID":     "ak",
				"STORAGE_SECRET_ACCESS_KEY": "sk",
			},
			wantErr: true,
		},
		{
			name:        "disallowing dynamic variants with empty presets.json fails",
			env:         map[string]string{"ALLOW_DYNAMIC_VARIANTS": "false"},
			presetsJSON: "{}",
			wantErr:     true,
		},
		{
			name: "disallowing dynamic variants uses built-in default preset when presets.json absent",
			env:  map[string]string{"ALLOW_DYNAMIC_VARIANTS": "false"},
			check: func(t *testing.T, cfg Config) {
				if _, ok := cfg.Presets["default"]; !ok {
					t.Fatal("expected built-in default preset")
				}
			},
		},
		{
			name:    "unknown auth mode fails",
			env:     map[string]string{"AUTH_MODE": "magic"},
			wantErr: true,
		},
		{
			name:    "unknown output mode fails",
			env:     map[string]string{"OUTPUT_MODE": "ftp"},
			wantErr: true,
		},
		{
			name:        "invalid presets.json unknown field fails fast",
			presetsJSON: `{"bad":{"unknown_field":true}}`,
			wantErr:     true,
		},
		{
			name:        "invalid presets.json trailing JSON fails fast",
			presetsJSON: `{}{}`,
			wantErr:     true,
		},
		{
			name:        "invalid variant effort fails",
			presetsJSON: `{"bad":{"variants":[{"name":"v1","width":400,"format":"jpeg","effort":3}]}}`,
			wantErr:     true,
		},
		{
			name:    "invalid boolean fails",
			env:     map[string]string{"ALLOW_DYNAMIC_VARIANTS": "maybe"},
			wantErr: true,
		},
		{
			name:    "negative rate limit fails",
			env:     map[string]string{"RATE_LIMIT_RPM": "-1"},
			wantErr: true,
		},
		{
			name: "zero rate limit disables rate limiting",
			env:  map[string]string{"RATE_LIMIT_RPM": "0", "RATE_LIMIT_BURST": "0"},
			check: func(t *testing.T, cfg Config) {
				if cfg.Auth.RateLimit.RequestsPerMinute != 0 || cfg.Auth.RateLimit.Burst != 0 {
					t.Fatalf("unexpected rate limit: %+v", cfg.Auth.RateLimit)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ParseEnv(mapGetenv(tc.env), []byte(tc.presetsJSON))
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !errors.Is(err, domain.ErrInvalidConfig) {
					t.Fatalf("err = %v, want ErrInvalidConfig", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}

func TestLoadWithPresetsPath(t *testing.T) {
	t.Run("reads custom presets.json file", func(t *testing.T) {
		dir := t.TempDir()
		presetsFile := filepath.Join(dir, "presets.json")
		content := `{"thumb":{"variants":[{"name":"thumb","width":300,"height":300,"fit":"cover","format":"webp","quality":80}]}}`
		if err := os.WriteFile(presetsFile, []byte(content), 0o600); err != nil {
			t.Fatalf("write presets.json: %v", err)
		}

		t.Setenv("PORT", "9090")
		t.Setenv("MAX_CONCURRENT_JOBS", "5")

		cfg, err := LoadWithPresetsPath(presetsFile)
		if err != nil {
			t.Fatalf("LoadWithPresetsPath() unexpected error: %v", err)
		}
		if cfg.Runtime.Port != "9090" {
			t.Fatalf("Port = %q, want 9090", cfg.Runtime.Port)
		}
		if cfg.Runtime.MaxConcurrentJobs != 5 {
			t.Fatalf("MaxConcurrentJobs = %d, want 5", cfg.Runtime.MaxConcurrentJobs)
		}
		if _, ok := cfg.Presets["thumb"]; !ok {
			t.Fatal("expected preset 'thumb' to be loaded")
		}
	})

	t.Run("missing presets.json falls back to default preset", func(t *testing.T) {
		cfg, err := LoadWithPresetsPath(filepath.Join(t.TempDir(), "missing.json"))
		if err != nil {
			t.Fatalf("LoadWithPresetsPath(missing) unexpected error: %v", err)
		}
		if _, ok := cfg.Presets["default"]; !ok {
			t.Fatal("expected built-in 'default' preset")
		}
	})
}

func TestRepoPresetsJSONIsValid(t *testing.T) {
	cfg, err := LoadWithPresetsPath(filepath.Join("..", "..", "presets.json"))
	if err != nil {
		t.Fatalf("repo presets.json invalid: %v", err)
	}
	if _, ok := cfg.Presets["default"]; !ok {
		t.Fatal("repo presets.json must define 'default' preset")
	}
}

func TestLoadDotEnv(t *testing.T) {
	t.Run("missing file is ignored", func(t *testing.T) {
		if err := LoadDotEnv(filepath.Join(t.TempDir(), "does-not-exist.env")); err != nil {
			t.Fatalf("LoadDotEnv(missing) unexpected error: %v", err)
		}
	})

	t.Run("loads values without overwriting existing OS env", func(t *testing.T) {
		dir := t.TempDir()
		envPath := filepath.Join(dir, ".env")
		content := `
# comment line
TEST_DOTENV_PLAIN=hello
export TEST_DOTENV_QUOTED="world\nline2"
TEST_DOTENV_SINGLE='raw-value'
TEST_DOTENV_EXISTING=from-file
`
		if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}

		t.Setenv("TEST_DOTENV_EXISTING", "from-os")
		t.Cleanup(func() {
			_ = os.Unsetenv("TEST_DOTENV_PLAIN")
			_ = os.Unsetenv("TEST_DOTENV_QUOTED")
			_ = os.Unsetenv("TEST_DOTENV_SINGLE")
		})

		if err := LoadDotEnv(envPath); err != nil {
			t.Fatalf("LoadDotEnv() error: %v", err)
		}
		if got := os.Getenv("TEST_DOTENV_PLAIN"); got != "hello" {
			t.Fatalf("TEST_DOTENV_PLAIN = %q, want hello", got)
		}
		if got := os.Getenv("TEST_DOTENV_QUOTED"); got != "world\nline2" {
			t.Fatalf("TEST_DOTENV_QUOTED = %q, want multiline", got)
		}
		if got := os.Getenv("TEST_DOTENV_SINGLE"); got != "raw-value" {
			t.Fatalf("TEST_DOTENV_SINGLE = %q, want raw-value", got)
		}
		if got := os.Getenv("TEST_DOTENV_EXISTING"); got != "from-os" {
			t.Fatalf("TEST_DOTENV_EXISTING = %q, want from-os", got)
		}
	})

	t.Run("malformed line returns ErrInvalidConfig", func(t *testing.T) {
		dir := t.TempDir()
		envPath := filepath.Join(dir, ".env")
		if err := os.WriteFile(envPath, []byte("INVALID_LINE_WITHOUT_EQUALS\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}
		if err := LoadDotEnv(envPath); !errors.Is(err, domain.ErrInvalidConfig) {
			t.Fatalf("err = %v, want ErrInvalidConfig", err)
		}
	})
}

func TestLoadRuntimeInvalidEnv(t *testing.T) {
	t.Setenv("VIPS_CONCURRENCY", "0")
	if _, err := LoadRuntimeFromEnv(); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}
