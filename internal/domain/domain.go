package domain

import (
	"context"
	"errors"
)

const (
	MaxUploadBytes        = 20 << 20   // 20 MB hard upload limit
	MaxImagePixels        = 25_000_000 // 25 MP pre-decode pixel limit
	CacheControlImmutable = "public, max-age=31536000, immutable"

	AuthModeNone     = "none"
	AuthModeFrontend = "frontend"
	AuthModeBackend  = "backend"

	OutputModeResponse = "response"
	OutputModeStorage  = "storage"
)

var (
	ErrInvalidConfig        = errors.New("invalid configuration")
	ErrNotFound             = errors.New("not found")
	ErrPayloadTooLarge      = errors.New("payload too large")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrUnprocessableImage   = errors.New("unprocessable image")
	ErrStorageUpload        = errors.New("storage upload failed")
)

// ImageProcessor defines the native image decoding and transformation contract.
type ImageProcessor interface {
	Probe(ctx context.Context, src []byte) (ImageMeta, error)
	Transform(ctx context.Context, src []byte, meta ImageMeta, spec VariantSpec) (EncodedVariant, error)
	Ready(ctx context.Context) error
}

// StorageUploader defines the object storage contract used in storage output mode.
type StorageUploader interface {
	Upload(ctx context.Context, obj UploadObject) error
	DeleteBatch(ctx context.Context, bucket string, keys []string) error
}

// PresetConfig defines a reusable set of image variants.
type PresetConfig struct {
	KeepOriginal bool          `json:"keep_original"`
	Variants     []VariantSpec `json:"variants"`
}

// VariantSpec defines a single output image transformation.
type VariantSpec struct {
	Name          string `json:"name"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Fit           string `json:"fit"`
	Gravity       string `json:"gravity"`
	Format        string `json:"format"`
	Quality       int    `json:"quality"`
	Effort        *int   `json:"effort,omitempty"`
	StripMetadata *bool  `json:"strip_metadata,omitempty"`
}

// ImageMeta contains probed header metadata for an uploaded image.
type ImageMeta struct {
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// EncodedVariant holds the encoded bytes and metadata of a generated variant.
type EncodedVariant struct {
	Name      string
	Format    string
	Width     int
	Height    int
	Data      []byte
	SizeBytes int
}

// UploadObject represents a single object to upload to S3-compatible storage.
type UploadObject struct {
	Bucket       string
	Key          string
	Data         []byte
	ContentType  string
	CacheControl string
}
