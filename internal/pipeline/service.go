package pipeline

import (
	"context"
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

const (
	maxConcurrentUploads = 4
	rollbackTimeout      = 5 * time.Second
)

// Service orchestrates image probing, sequential variant transformation, and optional parallel upload.
type Service struct {
	proc  domain.ImageProcessor
	store domain.StorageUploader
}

// New constructs a pipeline Service. store may be nil when operating exclusively in response mode.
func New(proc domain.ImageProcessor, store domain.StorageUploader) *Service {
	return &Service{
		proc:  proc,
		store: store,
	}
}

// TransformInput contains validated parameters for transforming an image without uploading to storage.
type TransformInput struct {
	Preset domain.PresetConfig
	Data   []byte
}

// TransformedVariant holds a single transformed image variant and its raw encoded bytes.
type TransformedVariant struct {
	Name        string
	Format      string
	Width       int
	Height      int
	SizeBytes   int
	ContentType string
	Data        []byte
}

// TransformResult holds source metadata, transformed variants, and timings.
type TransformResult struct {
	Source     domain.ImageMeta
	Variants   []TransformedVariant
	ProcessMS  int64
	DurationMS int64
}

// StorageTarget defines where uploaded objects should be written in storage mode.
type StorageTarget struct {
	Bucket        string
	Prefix        string
	PublicBaseURL string
}

// UploadInput contains validated parameters for transforming and uploading an image.
type UploadInput struct {
	Target     StorageTarget
	Preset     domain.PresetConfig
	AssetID    string
	PathPrefix string
	Data       []byte
}

// UploadedVariant describes a single generated and uploaded image variant.
type UploadedVariant struct {
	Name      string `json:"name"`
	Key       string `json:"key"`
	URL       string `json:"url,omitempty"`
	Format    string `json:"format"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int    `json:"size_bytes"`
}

// UploadResult holds uploaded variants and stage timings.
type UploadResult struct {
	Variants   []UploadedVariant
	ProcessMS  int64
	UploadMS   int64
	DurationMS int64
}

// Transform probes and sequentially transforms all variants without touching external storage.
func (s *Service) Transform(ctx context.Context, input TransformInput) (TransformResult, error) {
	totalStart := time.Now()

	meta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return TransformResult{}, err
	}

	specs := expandSpecs(input.Preset)
	variants := make([]TransformedVariant, 0, len(specs))
	processStart := time.Now()

	for _, spec := range specs {
		variant, err := s.proc.Transform(ctx, input.Data, meta, spec)
		if err != nil {
			return TransformResult{}, err
		}
		variants = append(variants, TransformedVariant{
			Name:        variant.Name,
			Format:      variant.Format,
			Width:       variant.Width,
			Height:      variant.Height,
			SizeBytes:   variant.SizeBytes,
			ContentType: contentTypeForFormat(variant.Format),
			Data:        variant.Data,
		})
	}

	return TransformResult{
		Source:     meta,
		Variants:   variants,
		ProcessMS:  time.Since(processStart).Milliseconds(),
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

// ProcessAndUpload probes, transforms sequentially, and uploads variants concurrently with atomic rollback on failure.
func (s *Service) ProcessAndUpload(ctx context.Context, input UploadInput) (UploadResult, error) {
	totalStart := time.Now()

	if s.store == nil {
		return UploadResult{}, fmt.Errorf("%w: storage uploader is not configured", domain.ErrStorageUpload)
	}

	meta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return UploadResult{}, err
	}

	specs := expandSpecs(input.Preset)

	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, maxConcurrentUploads)
	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		uploadedKeys []string
		firstUpload  error
	)

	baseURL := strings.TrimRight(strings.TrimSpace(input.Target.PublicBaseURL), "/")
	variants := make([]UploadedVariant, 0, len(specs))

	var processDur time.Duration
	var uploadStart time.Time
	var transformErr error

	for _, spec := range specs {
		mu.Lock()
		uploadFailed := firstUpload != nil
		mu.Unlock()
		if uploadFailed {
			break
		}

		tStart := time.Now()
		variant, err := s.proc.Transform(uploadCtx, input.Data, meta, spec)
		processDur += time.Since(tStart)
		if err != nil {
			transformErr = err
			cancel()
			break
		}

		key := buildObjectKey(input.Target.Prefix, input.PathPrefix, input.AssetID, variant.Name, variant.Format)
		uv := UploadedVariant{
			Name:      variant.Name,
			Key:       key,
			Format:    variant.Format,
			Width:     variant.Width,
			Height:    variant.Height,
			SizeBytes: variant.SizeBytes,
		}
		if baseURL != "" {
			uv.URL = baseURL + "/" + key
		}
		variants = append(variants, uv)

		if uploadStart.IsZero() {
			uploadStart = time.Now()
		}

		obj := domain.UploadObject{
			Bucket:       input.Target.Bucket,
			Key:          key,
			Data:         variant.Data,
			ContentType:  contentTypeForFormat(variant.Format),
			CacheControl: domain.CacheControlImmutable,
		}
		variant.Data = nil

		wg.Add(1)
		go func(o domain.UploadObject) {
			defer wg.Done()

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-uploadCtx.Done():
				return
			}

			if err := s.store.Upload(uploadCtx, o); err != nil {
				mu.Lock()
				if firstUpload == nil {
					firstUpload = err
					cancel()
				}
				mu.Unlock()
				return
			}

			mu.Lock()
			uploadedKeys = append(uploadedKeys, o.Key)
			mu.Unlock()
		}(obj)
	}

	wg.Wait()

	var uploadMS int64
	if !uploadStart.IsZero() {
		uploadMS = time.Since(uploadStart).Milliseconds()
	}

	if transformErr != nil || firstUpload != nil {
		if len(uploadedKeys) > 0 {
			rollbackCtx, rollbackCancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
			defer rollbackCancel()
			_ = s.store.DeleteBatch(rollbackCtx, input.Target.Bucket, uploadedKeys)
		}
		if firstUpload != nil {
			return UploadResult{}, fmt.Errorf("%w: %v", domain.ErrStorageUpload, firstUpload)
		}
		return UploadResult{}, transformErr
	}

	return UploadResult{
		Variants:   variants,
		ProcessMS:  processDur.Milliseconds(),
		UploadMS:   uploadMS,
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

func expandSpecs(preset domain.PresetConfig) []domain.VariantSpec {
	specs := make([]domain.VariantSpec, 0, len(preset.Variants)+1)
	specs = append(specs, preset.Variants...)
	if preset.KeepOriginal {
		specs = append(specs, domain.VariantSpec{
			Name:   "original",
			Format: "original",
		})
	}
	return specs
}

func buildAssetPrefix(storagePrefix, pathPrefix, assetID string) string {
	parts := make([]string, 0, 3)
	if storagePrefix != "" {
		parts = append(parts, storagePrefix)
	}
	if pathPrefix != "" {
		parts = append(parts, pathPrefix)
	}
	parts = append(parts, assetID)
	return path.Join(parts...) + "/"
}

func buildObjectKey(storagePrefix, pathPrefix, assetID, variantName, format string) string {
	fileName := fmt.Sprintf("%s.%s", variantName, format)
	parts := make([]string, 0, 4)
	if storagePrefix != "" {
		parts = append(parts, storagePrefix)
	}
	if pathPrefix != "" {
		parts = append(parts, pathPrefix)
	}
	parts = append(parts, assetID, fileName)
	return path.Join(parts...)
}

func contentTypeForFormat(format string) string {
	switch format {
	case "webp":
		return "image/webp"
	case "avif":
		return "image/avif"
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}
