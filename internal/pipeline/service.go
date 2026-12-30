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
	maxStepTimeout       = 30 * time.Second
)

// Service orchestrates image validation, asset steps, sequential transformation, and parallel upload.
type Service struct {
	proc     domain.ImageProcessor
	resolver domain.UploaderResolver
	steps    map[string]domain.StepRunner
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
	StepsMS    int64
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
	StepsMS    int64            `json:"steps_ms"`
	ProcessMS  int64            `json:"process_ms"`
	DurationMS int64            `json:"duration_ms"`
}

// New constructs a pipeline Service with a single static StorageUploader.
func New(proc domain.ImageProcessor, store domain.StorageUploader) *Service {
	return &Service{
		proc: proc,
		resolver: staticResolver{
			store: store,
		},
	}
}

// NewWithResolver constructs a pipeline Service that resolves uploaders per app.
func NewWithResolver(proc domain.ImageProcessor, resolver domain.UploaderResolver) *Service {
	return &Service{
		proc:     proc,
		resolver: resolver,
	}
}

// WithSteps registers pre-fan-out AssetStep runners keyed by step type.
func (s *Service) WithSteps(runners map[string]domain.StepRunner) *Service {
	if len(runners) == 0 {
		s.steps = nil
		return s
	}
	copied := make(map[string]domain.StepRunner, len(runners))
	for k, v := range runners {
		if v != nil {
			copied[k] = v
		}
	}
	s.steps = copied
	return s
}

type staticResolver struct {
	store domain.StorageUploader
}

func (r staticResolver) ResolveUploader(_ context.Context, _ domain.AppConfig) (domain.StorageUploader, error) {
	if r.store == nil {
		return nil, fmt.Errorf("%w: storage uploader is not configured", domain.ErrStorageUpload)
	}
	return r.store, nil
}

// Process validates, transforms sequentially, and uploads variants concurrently with rollback on failure.
func (s *Service) Process(ctx context.Context, input ProcessInput) (ProcessResult, error) {
	totalStart := time.Now()

	uploader, err := s.resolver.ResolveUploader(ctx, input.App)
	if err != nil {
		return ProcessResult{}, fmt.Errorf("%w: %v", domain.ErrStorageUpload, err)
	}

	originalMeta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return ProcessResult{}, err
	}

	assetCtx, stepsMS, err := s.runAssetSteps(ctx, input.Data, originalMeta, input.Preset.Steps)
	if err != nil {
		return ProcessResult{}, err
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

		srcData, srcMeta := assetCtx.Data, assetCtx.Meta
		if spec.Format == "original" {
			srcData, srcMeta = assetCtx.Original, originalMeta
		}

		tStart := time.Now()
		variant, err := s.proc.Transform(uploadCtx, srcData, srcMeta, spec)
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

			if err := uploader.Upload(uploadCtx, o); err != nil {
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
			_ = uploader.DeleteBatch(rollbackCtx, input.App.Storage.Bucket, uploadedKeys)
		}
		if firstUpload != nil {
			return ProcessResult{}, fmt.Errorf("%w: %v", domain.ErrStorageUpload, firstUpload)
		}
		return ProcessResult{}, transformErr
	}

	return ProcessResult{
		Variants:   variants,
		StepsMS:    stepsMS,
		ProcessMS:  processDur.Milliseconds(),
		UploadMS:   uploadMS,
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

// Preview validates and transforms variants sequentially without uploading to storage.
func (s *Service) Preview(ctx context.Context, input PreviewInput) (PreviewResult, error) {
	totalStart := time.Now()

	originalMeta, err := s.proc.Probe(ctx, input.Data)
	if err != nil {
		return PreviewResult{}, err
	}

	assetCtx, stepsMS, err := s.runAssetSteps(ctx, input.Data, originalMeta, input.Preset.Steps)
	if err != nil {
		return PreviewResult{}, err
	}

	specs := expandSpecs(input.Preset)
	variants := make([]PreviewVariant, 0, len(specs))
	processStart := time.Now()

	for _, spec := range specs {
		srcData, srcMeta := assetCtx.Data, assetCtx.Meta
		if spec.Format == "original" {
			srcData, srcMeta = assetCtx.Original, originalMeta
		}

		variant, err := s.proc.Transform(ctx, srcData, srcMeta, spec)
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
		Source:     originalMeta,
		Variants:   variants,
		StepsMS:    stepsMS,
		ProcessMS:  time.Since(processStart).Milliseconds(),
		DurationMS: time.Since(totalStart).Milliseconds(),
	}, nil
}

func hasEnabledSteps(steps []domain.AssetStep) bool {
	for _, step := range steps {
		if step.Enabled {
			return true
		}
	}
	return false
}

func (s *Service) runAssetSteps(ctx context.Context, data []byte, meta domain.ImageMeta, steps []domain.AssetStep) (domain.AssetContext, int64, error) {
	assetCtx := domain.AssetContext{
		Original: data,
		Data:     data,
		Meta:     meta,
	}
	if !hasEnabledSteps(steps) {
		return assetCtx, 0, nil
	}

	stepsStart := time.Now()
	for _, step := range steps {
		if !step.Enabled {
			continue
		}

		prevData := assetCtx.Data
		assetCtx.Mutated = false

		err := s.executeAssetStep(ctx, &assetCtx, step)
		if err != nil {
			if step.OnError == domain.StepOnErrorSkip && ctx.Err() == nil {
				assetCtx.Data = prevData
				assetCtx.Mutated = false
				continue
			}
			return domain.AssetContext{}, 0, err
		}

		if assetCtx.Mutated {
			prevData = nil
			newMeta, err := s.proc.Probe(ctx, assetCtx.Data)
			if err != nil {
				return domain.AssetContext{}, 0, err
			}
			assetCtx.Meta = newMeta
			assetCtx.Mutated = false
		}
		_ = prevData
	}

	return assetCtx, time.Since(stepsStart).Milliseconds(), nil
}

func (s *Service) executeAssetStep(ctx context.Context, assetCtx *domain.AssetContext, step domain.AssetStep) error {
	runner, ok := s.steps[step.Type]
	if !ok {
		return fmt.Errorf("%w: unknown asset step type %q", domain.ErrInvalidConfig, step.Type)
	}

	stepCtx := ctx
	if step.TimeoutMS > 0 {
		timeout := time.Duration(step.TimeoutMS) * time.Millisecond
		if timeout > maxStepTimeout {
			timeout = maxStepTimeout
		}
		var cancel context.CancelFunc
		stepCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	return runner.Run(stepCtx, assetCtx, step)
}

// DeleteAsset removes all variants for an asset inside the app's configured prefix.
func (s *Service) DeleteAsset(ctx context.Context, app domain.AppConfig, pathPrefix, assetID string) (int, error) {
	uploader, err := s.resolver.ResolveUploader(ctx, app)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", domain.ErrStorageUpload, err)
	}
	prefix := buildAssetPrefix(app.Storage.Prefix, pathPrefix, assetID)
	deleted, err := uploader.DeletePrefix(ctx, app.Storage.Bucket, prefix)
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
