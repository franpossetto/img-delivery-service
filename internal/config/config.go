package config

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"gopkg.in/yaml.v3"
)

const (
	maxVariantsPerPreset = 8
	maxVariantDimension  = 10_000
)

var (
	segmentRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	validFits = []string{"", "cover", "contain", "inside"}
	validGrav = []string{"", "center", "smart"}
	validFmts = []string{"webp", "avif", "jpeg", "png"}
)

type Runtime struct {
	Port              string
	LogLevel          string
	VipsConcurrency   int
	MaxConcurrentJobs int
	MaxQueueWait      time.Duration
	AllowedOrigins    []string
	StorageDriver     string
	SQLitePath        string
	MasterKey         string
	AdminToken        string
	StudioEnabled     bool
}

type Store struct {
	apps map[string]domain.AppConfig
	keys []keyEntry
}

type keyEntry struct {
	hash  [32]byte
	appID string
}

func LoadRuntimeFromEnv() (Runtime, error) {
	vipsConc, err := envInt("VIPS_CONCURRENCY", 2)
	if err != nil {
		return Runtime{}, err
	}
	maxJobs, err := envInt("MAX_CONCURRENT_JOBS", 3)
	if err != nil {
		return Runtime{}, err
	}
	queueWait, err := envDuration("MAX_QUEUE_WAIT", 5*time.Second)
	if err != nil {
		return Runtime{}, err
	}
	studioEnabled, err := envBool("STUDIO_ENABLED", false)
	if err != nil {
		return Runtime{}, err
	}

	return Runtime{
		Port:              envString("PORT", "8080"),
		LogLevel:          strings.ToLower(envString("LOG_LEVEL", "info")),
		VipsConcurrency:   vipsConc,
		MaxConcurrentJobs: maxJobs,
		MaxQueueWait:      queueWait,
		AllowedOrigins:    envCSV("ALLOWED_ORIGINS"),
		StorageDriver:     strings.ToLower(envString("STORAGE_DRIVER", "env")),
		SQLitePath:        envString("SQLITE_PATH", "/data/img-delivery.db"),
		MasterKey:         strings.TrimSpace(os.Getenv("MASTER_KEY")),
		AdminToken:        firstNonEmptyEnv("ADMIN_TOKEN", "STUDIO_ADMIN_TOKEN"),
		StudioEnabled:     studioEnabled,
	}, nil
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func envCSV(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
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

func LoadStoreFromEnv() (*Store, error) {
	raw := strings.TrimSpace(os.Getenv("APP_CONFIG"))
	if raw == "" {
		return nil, fmt.Errorf("%w: APP_CONFIG is required", domain.ErrInvalidConfig)
	}
	return ParseStore([]byte(raw))
}

func ParseStore(raw []byte) (*Store, error) {
	data := decodeConfigBytes(raw)

	var doc struct {
		Apps map[string]domain.AppConfig `yaml:"apps"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: parse APP_CONFIG: %v", domain.ErrInvalidConfig, err)
	}
	if len(doc.Apps) == 0 {
		return nil, fmt.Errorf("%w: apps must not be empty", domain.ErrInvalidConfig)
	}

	store := &Store{apps: make(map[string]domain.AppConfig, len(doc.Apps))}
	seenHashes := make(map[[32]byte]string)
	for appID, app := range doc.Apps {
		if !segmentRe.MatchString(appID) {
			return nil, fmt.Errorf("%w: invalid app id %q", domain.ErrInvalidConfig, appID)
		}
		app.ID = appID

		hashes, err := validateApp(&app)
		if err != nil {
			return nil, fmt.Errorf("%w: app %q: %v", domain.ErrInvalidConfig, appID, err)
		}
		for _, h := range hashes {
			if prevApp, exists := seenHashes[h]; exists {
				return nil, fmt.Errorf("%w: duplicate api_key_hash in app %q (already used by %q)", domain.ErrInvalidConfig, appID, prevApp)
			}
			seenHashes[h] = appID
			store.keys = append(store.keys, keyEntry{hash: h, appID: appID})
		}
		store.apps[appID] = app
	}

	return store, nil
}

func (s *Store) ResolveAppByKeyHash(hash [32]byte) (domain.AppConfig, bool) {
	for _, entry := range s.keys {
		if subtle.ConstantTimeCompare(entry.hash[:], hash[:]) == 1 {
			app, ok := s.apps[entry.appID]
			return app, ok
		}
	}
	return domain.AppConfig{}, false
}

func (s *Store) GetPreset(appID, presetName string) (domain.PresetConfig, bool) {
	app, ok := s.apps[appID]
	if !ok {
		return domain.PresetConfig{}, false
	}
	preset, ok := app.Presets[presetName]
	return preset, ok
}

func decodeConfigBytes(raw []byte) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") || strings.Contains(trimmed, ":") {
		return []byte(trimmed)
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
		return decoded
	}
	return raw
}

func validateApp(app *domain.AppConfig) ([][32]byte, error) {
	if len(app.APIKeyHashes) == 0 || len(app.APIKeyHashes) > 2 {
		return nil, fmt.Errorf("api_key_hashes must have 1 or 2 entries")
	}

	hashes := make([][32]byte, 0, len(app.APIKeyHashes))
	for _, h := range app.APIKeyHashes {
		decoded, err := hex.DecodeString(strings.TrimSpace(h))
		if err != nil || len(decoded) != 32 {
			return nil, fmt.Errorf("api_key_hashes entries must be 64-char sha256 hex")
		}
		var sum [32]byte
		copy(sum[:], decoded)
		hashes = append(hashes, sum)
	}

	if strings.TrimSpace(app.Storage.Bucket) == "" {
		return nil, fmt.Errorf("storage.bucket is required")
	}
	if !segmentRe.MatchString(app.Storage.Prefix) {
		return nil, fmt.Errorf("storage.prefix %q must match %s", app.Storage.Prefix, segmentRe.String())
	}

	for name, preset := range app.Presets {
		if !segmentRe.MatchString(name) {
			return nil, fmt.Errorf("invalid preset name %q", name)
		}
		if err := validatePreset(preset); err != nil {
			return nil, fmt.Errorf("preset %q: %w", name, err)
		}
	}
	return hashes, nil
}

// ValidateSegment checks that s is a safe path/identifier segment.
func ValidateSegment(s string) bool {
	return segmentRe.MatchString(s)
}

// ValidatePreset validates a preset configuration.
func ValidatePreset(p domain.PresetConfig) error {
	return validateVariants(p.Variants)
}

func validatePreset(p domain.PresetConfig) error {
	return ValidatePreset(p)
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

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %s must be a positive integer", domain.ErrInvalidConfig, key)
	}
	return n, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s must be a positive duration", domain.ErrInvalidConfig, key)
	}
	return d, nil
}

func envBool(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%w: %s must be a boolean", domain.ErrInvalidConfig, key)
	}
	return b, nil
}
