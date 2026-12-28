package pipeline

import (
	"context"
	"encoding/base64"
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

// Service orchestrates image validation, sequential transformation, and parallel upload.
type Service struct {
	proc  domain.ImageProcessor
	store domain.StorageUploader
}

// ProcessInput contains all validated parameters required to process an upload.
type ProcessInput struct {
	App        domain.AppConfig
	Preset     domain.PresetConfig
	AssetID    string
	PathPrefix string
	Data       []byte
}

// UploadedVariant describes a single generated and stored image variant.
type UploadedVariant struct {
	Name      string `json:"name"`
	Key       string `json:"key"`
	URL       string `json:"url,omitempty"`
	Format    string `json:"format"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SizeBytes int    `json:"size_bytes"`
}

// ProcessResult holds the uploaded variants and stage timings.
type ProcessResult struct {
	Variants   []UploadedVariant
	ProcessMS  int64
	UploadMS   int64
	DurationMS int64
}

// PreviewInput contains validated parameters for a dry-run transformation without S3 upload.
type PreviewInput struct {
	Preset domain.PresetConfig
	Data   []byte
}

// PreviewVariant describes a transformed variant returned inline by Preview.
type PreviewVariant struct {
	Name        string `json:"name"`
	Format      string `json:"format"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	SizeBytes   int    `json:"size_bytes"`
	ContentType string `json:"content_type"`
	DataBase64  string `json:"data_base64"`
}

// PreviewResult holds source metadata, transformed variants, and processing timing.
type PreviewResult struct {
	Source     domain.ImageMeta `json:"source"`
	Variants   []PreviewVariant `json:"variants"`
	ProcessMS  int64            `json:"process_ms"`
	DurationMS int64            `json:"duration_ms"`
}

// New constructs a pipeline Service.
func New(proc domain.ImageProcessor, store domain.StorageUploader) *Service {
	return &Service{
		proc:  proc,
		store: store,
	}
}

// Process validates, transforms sequentially, and uploads variants concurrently with rollback on failure.
func (s *Service) Process(ctx context.Context, input ProcessInput) (ProcessResult, error) {
	totalStart := time.Now()

	meta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return ProcessResult{}, err
	}

	specs := make([]domain.VariantSpec, 0, len(input.Preset.Variants)+1)
	specs = append(specs, input.Preset.Variants...)
	if input.Preset.KeepOriginal {
		specs = append(specs, domain.VariantSpec{
			Name:   "original",
			Format: "original",
		})
	}

	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, maxConcurrentUploads)
	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		uploadedKeys []string
		firstUpload  error
	)

	baseURL := strings.TrimRight(strings.TrimSpace(input.App.Storage.PublicBaseURL), "/")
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

		key := buildObjectKey(input.App.Storage.Prefix, input.PathPrefix, input.AssetID, variant.Name, variant.Format)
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
			Bucket:       input.App.Storage.Bucket,
			Key:          key,
			Data:         variant.Data,
			ContentType:  contentTypeForFormat(variant.Format),
			CacheControl: domain.CacheControlImmutable,
		}
		// Release variant.Data reference from this scope so GC can reclaim it once Upload finishes.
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
			_ = s.store.DeleteBatch(rollbackCtx, input.App.Storage.Bucket, uploadedKeys)
		}
		if firstUpload != nil {
			return ProcessResult{}, fmt.Errorf("%w: %v", domain.ErrStorageUpload, firstUpload)
		}
		return ProcessResult{}, transformErr
	}

	return ProcessResult{
		Variants:   variants,
		ProcessMS:  processDur.Milliseconds(),
		UploadMS:   uploadMS,
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

// Preview validates and transforms variants sequentially without uploading to storage.
func (s *Service) Preview(ctx context.Context, input PreviewInput) (PreviewResult, error) {
	totalStart := time.Now()

	meta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return PreviewResult{}, err
	}

	specs := expandSpecs(input.Preset)
	variants := make([]PreviewVariant, 0, len(specs))
	processStart := time.Now()

	for _, spec := range specs {
		variant, err := s.proc.Transform(ctx, input.Data, meta, spec)
		if err != nil {
			return PreviewResult{}, err
		}
		variants = append(variants, PreviewVariant{
			Name:        variant.Name,
			Format:      variant.Format,
			Width:       variant.Width,
			Height:      variant.Height,
			SizeBytes:   variant.SizeBytes,
			ContentType: contentTypeForFormat(variant.Format),
			DataBase64:  base64.StdEncoding.EncodeToString(variant.Data),
		})
	}

	return PreviewResult{
		Source:     meta,
		Variants:   variants,
		ProcessMS:  time.Since(processStart).Milliseconds(),
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

// DeleteAsset removes all variants for an asset inside the app's configured prefix.
func (s *Service) DeleteAsset(ctx context.Context, app domain.AppConfig, pathPrefix, assetID string) (int, error) {
	prefix := buildAssetPrefix(app.Storage.Prefix, pathPrefix, assetID)
	deleted, err := s.store.DeletePrefix(ctx, app.Storage.Bucket, prefix)
	if err != nil {
		return deleted, fmt.Errorf("%w: %v", domain.ErrStorageUpload, err)
	}
	return deleted, nil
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

func buildAssetPrefix(appPrefix, pathPrefix, assetID string) string {
	if pathPrefix == "" {
		return path.Join(appPrefix, assetID) + "/"
	}
	return path.Join(appPrefix, pathPrefix, assetID) + "/"
}

func buildObjectKey(appPrefix, pathPrefix, assetID, variantName, format string) string {
	fileName := fmt.Sprintf("%s.%s", variantName, format)
	if pathPrefix == "" {
		return path.Join(appPrefix, assetID, fileName)
	}
	return path.Join(appPrefix, pathPrefix, assetID, fileName)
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
