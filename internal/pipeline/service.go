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

	if _, err := s.proc.Probe(ctx, input.Data); err != nil {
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

	processStart := time.Now()
	encoded := make([]domain.EncodedVariant, 0, len(specs))
	objects := make([]domain.UploadObject, 0, len(specs))

	for _, spec := range specs {
		variant, err := s.proc.Transform(ctx, input.Data, spec)
		if err != nil {
			return ProcessResult{}, err
		}

		key := buildObjectKey(input.App.Storage.Prefix, input.PathPrefix, input.AssetID, variant.Name, variant.Format)
		encoded = append(encoded, variant)
		objects = append(objects, domain.UploadObject{
			Bucket:       input.App.Storage.Bucket,
			Key:          key,
			Data:         variant.Data,
			ContentType:  contentTypeForFormat(variant.Format),
			CacheControl: domain.CacheControlImmutable,
		})
	}
	processMS := time.Since(processStart).Milliseconds()

	uploadStart := time.Now()
	if err := s.uploadAllWithRollback(ctx, input.App.Storage.Bucket, objects); err != nil {
		return ProcessResult{}, err
	}
	uploadMS := time.Since(uploadStart).Milliseconds()

	baseURL := strings.TrimRight(strings.TrimSpace(input.App.Storage.PublicBaseURL), "/")
	variants := make([]UploadedVariant, 0, len(encoded))
	for i, v := range encoded {
		uv := UploadedVariant{
			Name:      v.Name,
			Key:       objects[i].Key,
			Format:    v.Format,
			Width:     v.Width,
			Height:    v.Height,
			SizeBytes: v.SizeBytes,
		}
		if baseURL != "" {
			uv.URL = baseURL + "/" + objects[i].Key
		}
		variants = append(variants, uv)
	}

	return ProcessResult{
		Variants:   variants,
		ProcessMS:  processMS,
		UploadMS:   uploadMS,
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

func (s *Service) uploadAllWithRollback(ctx context.Context, bucket string, objects []domain.UploadObject) error {
	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, maxConcurrentUploads)
	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		uploadedKeys []string
		firstErr     error
	)

	for _, obj := range objects {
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
				if firstErr == nil {
					firstErr = err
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

	if firstErr != nil {
		if len(uploadedKeys) > 0 {
			rollbackCtx, rollbackCancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
			defer rollbackCancel()
			_ = s.store.DeleteBatch(rollbackCtx, bucket, uploadedKeys)
		}
		return fmt.Errorf("%w: %v", domain.ErrStorageUpload, firstErr)
	}
	return nil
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
