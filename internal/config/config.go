package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

const (
	defaultPresetsPath   = "presets.json"
	maxVariantsPerPreset = 8
	maxVariantDimension  = 10_000
	defaultRateLimitRPM  = 60
	defaultRateLimitBrst = 15
)

var (
	segmentRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	validFits = []string{"", "cover", "contain", "inside"}
	validGrav = []string{"", "center", "smart"}
	validFmts = []string{"webp", "avif", "jpeg", "png"}
)

// Config holds the complete validated configuration for the service.
type Config struct {
	Runtime              RuntimeConfig
	Auth                 AuthConfig
	Output               OutputConfig
	AllowDynamicVariants bool
	Presets              map[string]domain.PresetConfig
}

// RuntimeConfig holds operational settings loaded from environment variables.
type RuntimeConfig struct {
	Port              string
	LogLevel          string
	VipsConcurrency   int
	MaxConcurrentJobs int
	MaxQueueWait      time.Duration
}

// AuthConfig controls how incoming HTTP requests are authenticated and rate-limited.
type AuthConfig struct {
	Mode      string
	Frontend  FrontendAuthConfig
	Backend   BackendAuthConfig
	RateLimit RateLimitConfig
}

// BackendAuthConfig configures static Bearer API key authentication for server-to-server callers.
type BackendAuthConfig struct {
	APIKeys []string
}

// FrontendAuthConfig configures browser-facing CORS and optional HS256 JWT verification.
type FrontendAuthConfig struct {
	AllowedOrigins     []string
	RequireSignedToken bool
	Issuer             string
	SigningSecret      string
}

// RateLimitConfig controls per-client token bucket rate limiting.
type RateLimitConfig struct {
	RequestsPerMinute int
	Burst             int
}

// OutputConfig controls whether processed images are returned in the HTTP response or uploaded to storage.
type OutputConfig struct {
	Mode    string
	Storage StorageConfig
}

// StorageConfig defines S3-compatible connection settings, bucket, key prefix, and optional public CDN URL.
type StorageConfig struct {
	Bucket          string
	Prefix          string
	PublicBaseURL   string
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

// DefaultPresets returns a fresh copy of the built-in default preset used when presets.json is absent.
func DefaultPresets() map[string]domain.PresetConfig {
	return map[string]domain.PresetConfig{
		"default": {
			KeepOriginal: false,
			Variants: []domain.VariantSpec{
				{
					Name:    "thumb",
					Width:   400,
					Height:  400,
					Fit:     "cover",
					Gravity: "smart",
					Format:  "webp",
					Quality: 80,
				},
				{
					Name:    "large",
					Width:   1200,
					Height:  1200,
					Fit:     "inside",
					Format:  "avif",
					Quality: 75,
				},
			},
		},
	}
}

// LoadDotEnv loads KEY=VALUE pairs from a local .env file into the process environment.
// Existing OS environment variables are never overwritten. Missing files are ignored.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("%w: open %q: %v", domain.ErrInvalidConfig, path, err)
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%w: %s:%d: expected KEY=VALUE", domain.ErrInvalidConfig, path, lineNum)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("%w: %s:%d: empty variable name", domain.ErrInvalidConfig, path, lineNum)
		}
		val := parseDotEnvValue(strings.TrimSpace(rawVal))
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return fmt.Errorf("%w: set %s: %v", domain.ErrInvalidConfig, key, err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("%w: read %q: %v", domain.ErrInvalidConfig, path, err)
	}
	return nil
}

func parseDotEnvValue(raw string) string {
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1]
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		inner := raw[1 : len(raw)-1]
		var b strings.Builder
		b.Grow(len(inner))
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
				i++
				switch inner[i] {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte('\\')
					b.WriteByte(inner[i])
				}
				continue
			}
			b.WriteByte(inner[i])
		}
		return b.String()
	}
	return raw
}

// Load parses and validates the complete service configuration from OS environment variables
// and the presets.json file in the working directory (falling back to DefaultPresets if absent).
func Load() (Config, error) {
	return LoadWithPresetsPath(defaultPresetsPath)
}

// LoadWithPresetsPath loads environment variables and reads presets from the given JSON file path.
// If the file does not exist, DefaultPresets is used.
func LoadWithPresetsPath(presetsPath string) (Config, error) {
	rawPresets, err := os.ReadFile(presetsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("%w: read %q: %v", domain.ErrInvalidConfig, presetsPath, err)
	}
	return ParseEnv(os.Getenv, rawPresets)
}

// LoadRuntimeFromEnv parses operational runtime settings from OS environment variables.
func LoadRuntimeFromEnv() (RuntimeConfig, error) {
	return parseRuntimeEnv(os.Getenv)
}

// ParseEnv parses and validates the complete service configuration using the supplied env lookup
// function and raw presets.json bytes (nil or empty falls back to DefaultPresets).
func ParseEnv(getenv func(string) string, rawPresets []byte) (Config, error) {
	runtimeCfg, err := parseRuntimeEnv(getenv)
	if err != nil {
		return Config{}, err
	}

	authMode := strings.ToLower(envString(getenv, "AUTH_MODE", domain.AuthModeNone))
	origins := parseCSV(getenv("AUTH_ALLOWED_ORIGINS"))
	apiKeys := parseCSV(getenv("AUTH_API_KEY"))

	defaultRequireSigned := authMode == domain.AuthModeFrontend
	requireSigned, err := envBool(getenv, "AUTH_REQUIRE_SIGNED_TOKEN", defaultRequireSigned)
	if err != nil {
		return Config{}, err
	}

	rpm, err := envNonNegativeInt(getenv, "RATE_LIMIT_RPM", defaultRateLimitRPM)
	if err != nil {
		return Config{}, err
	}
	burst, err := envNonNegativeInt(getenv, "RATE_LIMIT_BURST", defaultRateLimitBrst)
	if err != nil {
		return Config{}, err
	}

	outputMode := strings.ToLower(envString(getenv, "OUTPUT_MODE", domain.OutputModeResponse))
	allowDynamic, err := envBool(getenv, "ALLOW_DYNAMIC_VARIANTS", true)
	if err != nil {
		return Config{}, err
	}

	presets, err := parsePresetsJSON(rawPresets)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Runtime: runtimeCfg,
		Auth: AuthConfig{
			Mode: authMode,
			Frontend: FrontendAuthConfig{
				AllowedOrigins:     origins,
				RequireSignedToken: requireSigned,
				Issuer:             strings.TrimSpace(getenv("AUTH_JWT_ISSUER")),
				SigningSecret:      strings.TrimSpace(getenv("AUTH_SIGNING_SECRET")),
			},
			Backend: BackendAuthConfig{
				APIKeys: apiKeys,
			},
			RateLimit: RateLimitConfig{
				RequestsPerMinute: rpm,
				Burst:             burst,
			},
		},
		Output: OutputConfig{
			Mode: outputMode,
			Storage: StorageConfig{
				Bucket:          strings.TrimSpace(getenv("STORAGE_BUCKET")),
				Prefix:          strings.TrimSpace(getenv("STORAGE_PREFIX")),
				PublicBaseURL:   strings.TrimSpace(getenv("STORAGE_PUBLIC_URL")),
				Endpoint:        strings.TrimSpace(getenv("STORAGE_ENDPOINT")),
				Region:          envString(getenv, "STORAGE_REGION", "auto"),
				AccessKeyID:     strings.TrimSpace(getenv("STORAGE_ACCESS_KEY_ID")),
				SecretAccessKey: strings.TrimSpace(getenv("STORAGE_SECRET_ACCESS_KEY")),
			},
		},
		AllowDynamicVariants: allowDynamic,
		Presets:              presets,
	}

	if err := validate(cfg); err != nil {
		return Config{}, fmt.Errorf("%w: %v", domain.ErrInvalidConfig, err)
	}
	return cfg, nil
}

func parseRuntimeEnv(getenv func(string) string) (RuntimeConfig, error) {
	vipsConc, err := envPositiveInt(getenv, "VIPS_CONCURRENCY", 2)
	if err != nil {
		return RuntimeConfig{}, err
	}
	maxJobs, err := envPositiveInt(getenv, "MAX_CONCURRENT_JOBS", 3)
	if err != nil {
		return RuntimeConfig{}, err
	}
	queueWait, err := envPositiveDuration(getenv, "MAX_QUEUE_WAIT", 5*time.Second)
	if err != nil {
		return RuntimeConfig{}, err
	}

	return RuntimeConfig{
		Port:              envString(getenv, "PORT", "8080"),
		LogLevel:          strings.ToLower(envString(getenv, "LOG_LEVEL", "info")),
		VipsConcurrency:   vipsConc,
		MaxConcurrentJobs: maxJobs,
		MaxQueueWait:      queueWait,
	}, nil
}

func parsePresetsJSON(raw []byte) (map[string]domain.PresetConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return DefaultPresets(), nil
	}

	var presets map[string]domain.PresetConfig
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&presets); err != nil {
		return nil, fmt.Errorf("%w: parse presets.json: %v", domain.ErrInvalidConfig, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: parse presets.json: unexpected trailing content", domain.ErrInvalidConfig)
	}
	if presets == nil {
		return map[string]domain.PresetConfig{}, nil
	}
	return presets, nil
}

func validate(cfg Config) error {
	switch cfg.Auth.Mode {
	case domain.AuthModeNone:
		// Open mode for local testing or trusted private networks.
	case domain.AuthModeFrontend:
		if len(cfg.Auth.Frontend.AllowedOrigins) == 0 {
			return fmt.Errorf("AUTH_ALLOWED_ORIGINS is required when AUTH_MODE is %q", domain.AuthModeFrontend)
		}
		if cfg.Auth.Frontend.RequireSignedToken && cfg.Auth.Frontend.SigningSecret == "" {
			return fmt.Errorf("AUTH_SIGNING_SECRET is required when AUTH_MODE is %q and AUTH_REQUIRE_SIGNED_TOKEN is true (or set AUTH_REQUIRE_SIGNED_TOKEN=false)", domain.AuthModeFrontend)
		}
	case domain.AuthModeBackend:
		if len(cfg.Auth.Backend.APIKeys) == 0 {
			return fmt.Errorf("AUTH_API_KEY is required when AUTH_MODE is %q", domain.AuthModeBackend)
		}
	default:
		return fmt.Errorf("unsupported AUTH_MODE %q; allowed: %s, %s, %s", cfg.Auth.Mode, domain.AuthModeNone, domain.AuthModeFrontend, domain.AuthModeBackend)
	}

	if cfg.Auth.RateLimit.RequestsPerMinute < 0 || cfg.Auth.RateLimit.Burst < 0 {
		return fmt.Errorf("RATE_LIMIT_RPM and RATE_LIMIT_BURST must be non-negative")
	}

	switch cfg.Output.Mode {
	case domain.OutputModeResponse:
		// No storage config required.
	case domain.OutputModeStorage:
		if cfg.Output.Storage.Bucket == "" {
			return fmt.Errorf("STORAGE_BUCKET is required when OUTPUT_MODE is %q", domain.OutputModeStorage)
		}
		if cfg.Output.Storage.AccessKeyID == "" {
			return fmt.Errorf("STORAGE_ACCESS_KEY_ID is required when OUTPUT_MODE is %q", domain.OutputModeStorage)
		}
		if cfg.Output.Storage.SecretAccessKey == "" {
			return fmt.Errorf("STORAGE_SECRET_ACCESS_KEY is required when OUTPUT_MODE is %q", domain.OutputModeStorage)
		}
		if cfg.Output.Storage.Prefix != "" && !ValidatePathPrefix(cfg.Output.Storage.Prefix) {
			return fmt.Errorf("STORAGE_PREFIX %q contains invalid segments", cfg.Output.Storage.Prefix)
		}
	default:
		return fmt.Errorf("unsupported OUTPUT_MODE %q; allowed: %s, %s", cfg.Output.Mode, domain.OutputModeResponse, domain.OutputModeStorage)
	}

	for name, preset := range cfg.Presets {
		if !ValidateSegment(name) {
			return fmt.Errorf("invalid preset name %q", name)
		}
		if err := ValidatePreset(preset); err != nil {
			return fmt.Errorf("preset %q: %w", name, err)
		}
	}

	if !cfg.AllowDynamicVariants && len(cfg.Presets) == 0 {
		return fmt.Errorf("at least one preset is required when ALLOW_DYNAMIC_VARIANTS is false")
	}

	return nil
}

// ValidateSegment checks that s is a safe path or identifier segment.
func ValidateSegment(s string) bool {
	return segmentRe.MatchString(s)
}

// ValidatePathPrefix checks that p is a slash-delimited sequence of safe segments without leading/trailing slashes.
func ValidatePathPrefix(p string) bool {
	if p == "" || strings.ContainsRune(p, '\x00') || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if !segmentRe.MatchString(seg) {
			return false
		}
	}
	return true
}

// ValidatePreset validates a preset configuration.
func ValidatePreset(p domain.PresetConfig) error {
	if len(p.Variants) == 0 && p.KeepOriginal {
		return nil
	}
	return validateVariants(p.Variants)
}

// ValidateDynamicVariants validates request-supplied variant specs.
func ValidateDynamicVariants(variants []domain.VariantSpec) error {
	return validateVariants(variants)
}

func validateVariants(variants []domain.VariantSpec) error {
	if len(variants) == 0 || len(variants) > maxVariantsPerPreset {
		return fmt.Errorf("variants count must be between 1 and %d", maxVariantsPerPreset)
	}
	seen := make(map[string]struct{}, len(variants))
	for _, v := range variants {
		if !segmentRe.MatchString(v.Name) {
			return fmt.Errorf("invalid variant name %q", v.Name)
		}
		if _, dup := seen[v.Name]; dup {
			return fmt.Errorf("duplicate variant name %q", v.Name)
		}
		seen[v.Name] = struct{}{}

		if v.Width < 0 || v.Height < 0 || v.Width > maxVariantDimension || v.Height > maxVariantDimension {
			return fmt.Errorf("variant %q dimensions must be 0..%d", v.Name, maxVariantDimension)
		}
		if !slices.Contains(validFits, v.Fit) {
			return fmt.Errorf("variant %q has invalid fit %q", v.Name, v.Fit)
		}
		if !slices.Contains(validGrav, v.Gravity) {
			return fmt.Errorf("variant %q has invalid gravity %q", v.Name, v.Gravity)
		}
		if !slices.Contains(validFmts, v.Format) {
			return fmt.Errorf("variant %q has invalid format %q", v.Name, v.Format)
		}
		if v.Quality < 0 || v.Quality > 100 {
			return fmt.Errorf("variant %q quality must be 0..100", v.Name)
		}
		if err := validateEffort(v.Name, v.Format, v.Effort); err != nil {
			return err
		}
	}
	return nil
}

func validateEffort(name, format string, effort *int) error {
	if effort == nil {
		return nil
	}
	e := *effort
	switch format {
	case "avif":
		if e < 0 || e > 9 {
			return fmt.Errorf("variant %q avif effort must be 0..9", name)
		}
	case "webp":
		if e < 0 || e > 6 {
			return fmt.Errorf("variant %q webp effort must be 0..6", name)
		}
	case "png":
		if e < 1 || e > 10 {
			return fmt.Errorf("variant %q png effort must be 1..10", name)
		}
	default:
		return fmt.Errorf("variant %q effort is not supported for format %q", name, format)
	}
	return nil
}

func parseCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func envString(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(getenv func(string) string, key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%w: %s must be a boolean (true or false)", domain.ErrInvalidConfig, key)
	}
	return b, nil
}

func envPositiveInt(getenv func(string) string, key string, fallback int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %s must be a positive integer", domain.ErrInvalidConfig, key)
	}
	return n, nil
}

func envNonNegativeInt(getenv func(string) string, key string, fallback int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer", domain.ErrInvalidConfig, key)
	}
	return n, nil
}

func envPositiveDuration(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s must be a positive duration", domain.ErrInvalidConfig, key)
	}
	return d, nil
}
