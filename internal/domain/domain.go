package domain

import (
	"context"
	"errors"
)

const (
	MaxUploadBytes        = 20 << 20   // 20 MB hard upload limit
	MaxImagePixels        = 25_000_000 // 25 MP pre-decode pixel limit
	CacheControlImmutable = "public, max-age=31536000, immutable"
)

var (
	ErrNotImplemented       = errors.New("not implemented")
	ErrInvalidConfig        = errors.New("invalid configuration")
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

type ConfigStore interface {
	ResolveAppByKeyHash(hash [32]byte) (AppConfig, bool)
	GetPreset(appID, presetName string) (PresetConfig, bool)
}

type AppConfig struct {
	ID           string                  `yaml:"-"`
	APIKeyHashes []string                `yaml:"api_key_hashes"`
	Storage      StorageConfig           `yaml:"storage"`
	RateLimit    RateLimitConfig         `yaml:"rate_limit"`
	Presets      map[string]PresetConfig `yaml:"presets"`
}

type StorageConfig struct {
	Bucket        string `yaml:"bucket"`
	Prefix        string `yaml:"prefix"`
	PublicBaseURL string `yaml:"public_base_url"`
}

type RateLimitConfig struct {
	RequestsPerMinute int `yaml:"requests_per_minute"`
	Burst             int `yaml:"burst"`
}

type PresetConfig struct {
	KeepOriginal bool          `yaml:"keep_original"`
	Variants     []VariantSpec `yaml:"variants"`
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
