package domain

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	MaxUploadBytes        = 20 << 20   // 20 MB hard upload limit
	MaxImagePixels        = 25_000_000 // 25 MP pre-decode pixel limit
	CacheControlImmutable = "public, max-age=31536000, immutable"

	StepOnErrorFail = "fail"
	StepOnErrorSkip = "skip"
)

var (
	ErrNotImplemented       = errors.New("not implemented")
	ErrInvalidConfig        = errors.New("invalid configuration")
	ErrNotFound             = errors.New("not found")
	ErrConflict             = errors.New("conflict")
	ErrPayloadTooLarge      = errors.New("payload too large")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrUnprocessableImage   = errors.New("unprocessable image")
	ErrStorageUpload        = errors.New("storage upload failed")
)

type ImageProcessor interface {
	Probe(ctx context.Context, src []byte) (ImageMeta, error)
	Transform(ctx context.Context, src []byte, meta ImageMeta, spec VariantSpec) (EncodedVariant, error)
	Ready(ctx context.Context) error
}

type StorageUploader interface {
	Upload(ctx context.Context, obj UploadObject) error
	DeleteBatch(ctx context.Context, bucket string, keys []string) error
	DeletePrefix(ctx context.Context, bucket, prefix string) (int, error)
}

// ConnectionTester verifies connectivity and optionally write/delete permissions on a bucket.
type ConnectionTester interface {
	TestConnection(ctx context.Context, bucket string, dryWrite bool) error
}

// UploaderResolver resolves the StorageUploader for a given application.
type UploaderResolver interface {
	ResolveUploader(ctx context.Context, app AppConfig) (StorageUploader, error)
}

type ConfigStore interface {
	ResolveAppByKeyHash(hash [32]byte) (AppConfig, bool)
	GetPreset(appID, presetName string) (PresetConfig, bool)
}

// StorageConnection represents a configured storage backend (S3-compatible or local).
type StorageConnection struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Provider        string    `json:"provider"`
	Endpoint        string    `json:"endpoint,omitempty"`
	Region          string    `json:"region,omitempty"`
	Bucket          string    `json:"bucket,omitempty"`
	PublicBaseURL   string    `json:"public_base_url,omitempty"`
	LocalRoot       string    `json:"local_root,omitempty"`
	AccessKeyID     string    `json:"-"`
	SecretAccessKey string    `json:"-"`
	HasCredentials  bool      `json:"has_credentials"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// APIKeyInfo describes a stored API key without exposing the secret or full hash.
type APIKeyInfo struct {
	ID        string    `json:"id"`
	AppID     string    `json:"app_id"`
	Label     string    `json:"label"`
	KeyPrefix string    `json:"key_prefix"`
	CreatedAt time.Time `json:"created_at"`
}

// ConfigAdminStore defines write/management operations for dynamic ConfigStore implementations.
type ConfigAdminStore interface {
	ConfigStore
	ListConnections(ctx context.Context) ([]StorageConnection, error)
	GetConnection(ctx context.Context, id string) (StorageConnection, error)
	CreateConnection(ctx context.Context, conn StorageConnection) (StorageConnection, error)
	UpdateConnection(ctx context.Context, conn StorageConnection) (StorageConnection, error)
	DeleteConnection(ctx context.Context, id string) error

	ListApps(ctx context.Context) ([]AppConfig, error)
	GetApp(ctx context.Context, id string) (AppConfig, error)
	CreateApp(ctx context.Context, app AppConfig) (AppConfig, error)
	UpdateApp(ctx context.Context, app AppConfig) (AppConfig, error)
	DeleteApp(ctx context.Context, id string) error

	ListAPIKeys(ctx context.Context, appID string) ([]APIKeyInfo, error)
	AddAPIKey(ctx context.Context, appID, label string, keyHash [32]byte, keyPrefix string) (APIKeyInfo, error)
	DeleteAPIKey(ctx context.Context, appID, keyID string) error

	UpsertPreset(ctx context.Context, appID, name string, preset PresetConfig) error
	DeletePreset(ctx context.Context, appID, name string) error
	ImportPresets(ctx context.Context, appID string, presets map[string]PresetConfig, replace bool) error
	ExportPresets(ctx context.Context, appID string) (map[string]PresetConfig, error)
}

type AppConfig struct {
	ID           string                  `yaml:"-" json:"id"`
	APIKeyHashes []string                `yaml:"api_key_hashes" json:"-"`
	Storage      StorageConfig           `yaml:"storage" json:"storage"`
	RateLimit    RateLimitConfig         `yaml:"rate_limit" json:"rate_limit"`
	Presets      map[string]PresetConfig `yaml:"presets" json:"presets"`
}

type StorageConfig struct {
	ConnectionID  string `yaml:"connection_id,omitempty" json:"connection_id,omitempty"`
	Bucket        string `yaml:"bucket" json:"bucket"`
	Prefix        string `yaml:"prefix" json:"prefix"`
	PublicBaseURL string `yaml:"public_base_url" json:"public_base_url"`
}

type RateLimitConfig struct {
	RequestsPerMinute int `yaml:"requests_per_minute" json:"requests_per_minute"`
	Burst             int `yaml:"burst" json:"burst"`
}

type PresetConfig struct {
	KeepOriginal bool          `yaml:"keep_original" json:"keep_original"`
	Steps        []AssetStep   `yaml:"steps,omitempty" json:"steps,omitempty"`
	Variants     []VariantSpec `yaml:"variants" json:"variants"`
}

// AssetStep defines a single pre-fan-out operation executed once per uploaded asset.
type AssetStep struct {
	ID        string          `yaml:"id" json:"id"`
	Type      string          `yaml:"type" json:"type"`
	Enabled   bool            `yaml:"enabled" json:"enabled"`
	TimeoutMS int             `yaml:"timeout_ms,omitempty" json:"timeout_ms,omitempty"`
	OnError   string          `yaml:"on_error,omitempty" json:"on_error,omitempty"`
	Params    json.RawMessage `yaml:"params,omitempty" json:"params,omitempty"`
}

type yamlAssetStep struct {
	ID        string `yaml:"id"`
	Type      string `yaml:"type"`
	Enabled   bool   `yaml:"enabled"`
	TimeoutMS int    `yaml:"timeout_ms,omitempty"`
	OnError   string `yaml:"on_error,omitempty"`
	Params    any    `yaml:"params,omitempty"`
}

// UnmarshalYAML decodes an AssetStep from YAML, converting any params mapping into json.RawMessage.
func (s *AssetStep) UnmarshalYAML(value *yaml.Node) error {
	var raw yamlAssetStep
	if err := value.Decode(&raw); err != nil {
		return err
	}
	var params json.RawMessage
	if raw.Params != nil {
		b, err := json.Marshal(raw.Params)
		if err != nil {
			return err
		}
		params = b
	}
	*s = AssetStep{
		ID:        raw.ID,
		Type:      raw.Type,
		Enabled:   raw.Enabled,
		TimeoutMS: raw.TimeoutMS,
		OnError:   raw.OnError,
		Params:    params,
	}
	return nil
}

// MarshalYAML encodes an AssetStep to YAML, preserving Params as structured YAML.
func (s AssetStep) MarshalYAML() (any, error) {
	var params any
	if len(s.Params) > 0 {
		if err := json.Unmarshal(s.Params, &params); err != nil {
			return nil, err
		}
	}
	return yamlAssetStep{
		ID:        s.ID,
		Type:      s.Type,
		Enabled:   s.Enabled,
		TimeoutMS: s.TimeoutMS,
		OnError:   s.OnError,
		Params:    params,
	}, nil
}

// AssetContext carries the raw upload, active working bytes, and probed metadata across AssetSteps.
type AssetContext struct {
	Original []byte
	Data     []byte
	Meta     ImageMeta
	Mutated  bool
}

// StepRunner executes a single pre-fan-out AssetStep on an AssetContext.
type StepRunner interface {
	Run(ctx context.Context, asset *AssetContext, step AssetStep) error
}

type VariantSpec struct {
	Name          string `yaml:"name" json:"name"`
	Width         int    `yaml:"width" json:"width"`
	Height        int    `yaml:"height" json:"height"`
	Fit           string `yaml:"fit" json:"fit"`
	Gravity       string `yaml:"gravity" json:"gravity"`
	Format        string `yaml:"format" json:"format"`
	Quality       int    `yaml:"quality" json:"quality"`
	Effort        *int   `yaml:"effort,omitempty" json:"effort,omitempty"`
	StripMetadata *bool  `yaml:"strip_metadata" json:"strip_metadata"`
}

type ImageMeta struct {
	Format string
	Width  int
	Height int
}

type EncodedVariant struct {
	Name      string
	Format    string
	Width     int
	Height    int
	Data      []byte
	SizeBytes int
}

type UploadObject struct {
	Bucket       string
	Key          string
	Data         []byte
	ContentType  string
	CacheControl string
}
