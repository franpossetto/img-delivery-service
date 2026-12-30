package pipeline_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

type mockProcessor struct {
	probeErr     error
	transformErr error
	probeCalls   int
	probeMeta    func(src []byte) domain.ImageMeta
	transformLog []transformCall
	order        []string
	mu           sync.Mutex
}

type transformCall struct {
	name string
	data []byte
	meta domain.ImageMeta
}

func (m *mockProcessor) Probe(_ context.Context, src []byte) (domain.ImageMeta, error) {
	m.mu.Lock()
	m.probeCalls++
	m.mu.Unlock()
	if m.probeErr != nil {
		return domain.ImageMeta{}, m.probeErr
	}
	if m.probeMeta != nil {
		return m.probeMeta(src), nil
	}
	return domain.ImageMeta{Format: "jpeg", Width: 1000, Height: 800}, nil
}

func (m *mockProcessor) Transform(_ context.Context, src []byte, meta domain.ImageMeta, spec domain.VariantSpec) (domain.EncodedVariant, error) {
	if m.transformErr != nil {
		return domain.EncodedVariant{}, m.transformErr
	}
	m.mu.Lock()
	m.order = append(m.order, spec.Name)
	m.transformLog = append(m.transformLog, transformCall{
		name: spec.Name,
		data: append([]byte(nil), src...),
		meta: meta,
	})
	m.mu.Unlock()

	fmtOut := spec.Format
	if fmtOut == "original" {
		fmtOut = "jpeg"
	}
	return domain.EncodedVariant{
		Name:      spec.Name,
		Format:    fmtOut,
		Width:     spec.Width,
		Height:    spec.Height,
		Data:      []byte("encoded-" + spec.Name),
		SizeBytes: len("encoded-" + spec.Name),
	}, nil
}

func (m *mockProcessor) Ready(context.Context) error { return nil }

type mockUploader struct {
	mu          sync.Mutex
	uploaded    map[string]domain.UploadObject
	failKey     string
	waitForKey  string
	deletedKeys []string
	deleteCalls int
}

func (m *mockUploader) Upload(ctx context.Context, obj domain.UploadObject) error {
	if m.failKey != "" && obj.Key == m.failKey {
		if m.waitForKey != "" {
			for {
				m.mu.Lock()
				_, ready := m.uploaded[m.waitForKey]
				m.mu.Unlock()
				if ready || ctx.Err() != nil {
					break
				}
			}
		}
		return errors.New("simulated s3 failure")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.uploaded == nil {
		m.uploaded = make(map[string]domain.UploadObject)
	}
	m.uploaded[obj.Key] = obj
	return nil
}

func (m *mockUploader) DeleteBatch(_ context.Context, _ string, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteCalls++
	m.deletedKeys = append(m.deletedKeys, keys...)
	return nil
}

func (m *mockUploader) DeletePrefix(_ context.Context, _ string, prefix string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteCalls++
	m.deletedKeys = append(m.deletedKeys, prefix)
	return 0, nil
}

func TestPipelineProcessSuccess(t *testing.T) {
	proc := &mockProcessor{}
	store := &mockUploader{}
	svc := pipeline.New(proc, store)

	res, err := svc.Process(context.Background(), pipeline.ProcessInput{
		App: domain.AppConfig{
			ID: "app-a",
			Storage: domain.StorageConfig{
				Bucket:        "media-assets",
				Prefix:        "app-a",
				PublicBaseURL: "https://cdn.example.com/",
			},
		},
		Preset: domain.PresetConfig{
			KeepOriginal: true,
			Variants: []domain.VariantSpec{
				{Name: "thumb", Width: 400, Height: 300, Format: "webp"},
				{Name: "hero", Width: 1200, Height: 800, Format: "avif"},
			},
		},
		AssetID:    "asset-123",
		PathPrefix: "catalog/42",
		Data:       []byte("raw-jpeg"),
	})
	if err != nil {
		t.Fatalf("Process() unexpected error: %v", err)
	}

	if proc.probeCalls != 1 {
		t.Fatalf("probeCalls = %d, want 1", proc.probeCalls)
	}
	if len(res.Variants) != 3 {
		t.Fatalf("variants len = %d, want 3", len(res.Variants))
	}
	wantKeys := []string{
		"app-a/catalog/42/asset-123/thumb.webp",
		"app-a/catalog/42/asset-123/hero.avif",
		"app-a/catalog/42/asset-123/original.jpeg",
	}
	for i, wantKey := range wantKeys {
		if res.Variants[i].Key != wantKey {
			t.Fatalf("variant[%d].Key = %q, want %q", i, res.Variants[i].Key, wantKey)
		}
		if res.Variants[i].URL != "https://cdn.example.com/"+wantKey {
			t.Fatalf("variant[%d].URL = %q", i, res.Variants[i].URL)
		}
	}
	if len(store.uploaded) != 3 {
		t.Fatalf("uploaded count = %d, want 3", len(store.uploaded))
	}
	if store.deleteCalls != 0 {
		t.Fatalf("deleteCalls = %d, want 0", store.deleteCalls)
	}
}

func TestPipelineRollbackOnPartialUploadFailure(t *testing.T) {
	proc := &mockProcessor{}
	store := &mockUploader{
		failKey:    "app-a/asset-1/hero.avif",
		waitForKey: "app-a/asset-1/thumb.webp",
	}
	svc := pipeline.New(proc, store)

	_, err := svc.Process(context.Background(), pipeline.ProcessInput{
		App: domain.AppConfig{
			ID: "app-a",
			Storage: domain.StorageConfig{
				Bucket: "media-assets",
				Prefix: "app-a",
			},
		},
		Preset: domain.PresetConfig{
			Variants: []domain.VariantSpec{
				{Name: "thumb", Width: 400, Height: 300, Format: "webp"},
				{Name: "hero", Width: 1200, Height: 800, Format: "avif"},
			},
		},
		AssetID: "asset-1",
		Data:    []byte("raw-jpeg"),
	})
	if !errors.Is(err, domain.ErrStorageUpload) {
		t.Fatalf("err = %v, want ErrStorageUpload", err)
	}
	if store.deleteCalls != 1 {
		t.Fatalf("deleteCalls = %d, want 1", store.deleteCalls)
	}
	if len(store.deletedKeys) != 1 || store.deletedKeys[0] != "app-a/asset-1/thumb.webp" {
		t.Fatalf("deletedKeys = %v, want [app-a/asset-1/thumb.webp]", store.deletedKeys)
	}
}

type mockStepRunner struct {
	fn func(ctx context.Context, asset *domain.AssetContext, step domain.AssetStep) error
}

func (r mockStepRunner) Run(ctx context.Context, asset *domain.AssetContext, step domain.AssetStep) error {
	return r.fn(ctx, asset, step)
}

func TestPipelineAssetStepsProcessAndPreviewParity(t *testing.T) {
	proc := &mockProcessor{
		probeMeta: func(src []byte) domain.ImageMeta {
			if bytes.Equal(src, []byte("mutated-png")) {
				return domain.ImageMeta{Format: "png", Width: 500, Height: 400}
			}
			return domain.ImageMeta{Format: "jpeg", Width: 2000, Height: 1600}
		},
	}
	store := &mockUploader{}
	svc := pipeline.New(proc, store).WithSteps(map[string]domain.StepRunner{
		"mutate": mockStepRunner{fn: func(_ context.Context, asset *domain.AssetContext, _ domain.AssetStep) error {
			asset.Data = []byte("mutated-png")
			asset.Mutated = true
			return nil
		}},
		"disabled_should_not_run": mockStepRunner{fn: func(_ context.Context, _ *domain.AssetContext, _ domain.AssetStep) error {
			return errors.New("disabled step should not run")
		}},
	})

	preset := domain.PresetConfig{
		KeepOriginal: true,
		Steps: []domain.AssetStep{
			{ID: "s0", Type: "disabled_should_not_run", Enabled: false},
			{ID: "s1", Type: "mutate", Enabled: true},
		},
		Variants: []domain.VariantSpec{
			{Name: "thumb", Width: 200, Height: 200, Format: "webp"},
		},
	}

	// Verify Process
	_, err := svc.Process(context.Background(), pipeline.ProcessInput{
		App: domain.AppConfig{
			ID:      "app-a",
			Storage: domain.StorageConfig{Bucket: "b", Prefix: "app-a"},
		},
		Preset:  preset,
		AssetID: "asset-1",
		Data:    []byte("raw-jpeg"),
	})
	if err != nil {
		t.Fatalf("Process() unexpected error: %v", err)
	}
	if proc.probeCalls != 2 {
		t.Fatalf("Process probeCalls = %d, want 2 (initial + post-mutation)", proc.probeCalls)
	}
	if len(proc.transformLog) != 2 {
		t.Fatalf("transformLog len = %d, want 2", len(proc.transformLog))
	}
	if !bytes.Equal(proc.transformLog[0].data, []byte("mutated-png")) || proc.transformLog[0].meta.Width != 500 {
		t.Fatalf("thumb transform got data=%q meta=%+v, want mutated-png 500x400", proc.transformLog[0].data, proc.transformLog[0].meta)
	}
	if !bytes.Equal(proc.transformLog[1].data, []byte("raw-jpeg")) || proc.transformLog[1].meta.Width != 2000 {
		t.Fatalf("original transform got data=%q meta=%+v, want raw-jpeg 2000x1600", proc.transformLog[1].data, proc.transformLog[1].meta)
	}

	// Verify Preview parity
	proc.probeCalls = 0
	proc.transformLog = nil
	prevRes, err := svc.Preview(context.Background(), pipeline.PreviewInput{
		Preset: preset,
		Data:   []byte("raw-jpeg"),
	})
	if err != nil {
		t.Fatalf("Preview() unexpected error: %v", err)
	}
	if proc.probeCalls != 2 {
		t.Fatalf("Preview probeCalls = %d, want 2", proc.probeCalls)
	}
	if prevRes.Source.Width != 2000 || len(prevRes.Variants) != 2 {
		t.Fatalf("unexpected PreviewResult: source=%+v variants=%d", prevRes.Source, len(prevRes.Variants))
	}
	if !bytes.Equal(proc.transformLog[0].data, []byte("mutated-png")) {
		t.Fatalf("Preview thumb got data=%q, want mutated-png", proc.transformLog[0].data)
	}
	if !bytes.Equal(proc.transformLog[1].data, []byte("raw-jpeg")) {
		t.Fatalf("Preview original got data=%q, want raw-jpeg", proc.transformLog[1].data)
	}
}

func TestPipelineAssetStepsErrorHandlingAndTimeout(t *testing.T) {
	proc := &mockProcessor{}
	store := &mockUploader{}
	svc := pipeline.New(proc, store).WithSteps(map[string]domain.StepRunner{
		"fail_step": mockStepRunner{fn: func(_ context.Context, asset *domain.AssetContext, _ domain.AssetStep) error {
			asset.Data = []byte("corrupt-partial")
			asset.Mutated = true
			return domain.ErrUnprocessableImage
		}},
		"slow_step": mockStepRunner{fn: func(ctx context.Context, _ *domain.AssetContext, _ domain.AssetStep) error {
			<-ctx.Done()
			return ctx.Err()
		}},
	})

	// on_error=skip restores previous Data and continues
	_, err := svc.Preview(context.Background(), pipeline.PreviewInput{
		Preset: domain.PresetConfig{
			Steps: []domain.AssetStep{
				{ID: "s1", Type: "fail_step", Enabled: true, OnError: domain.StepOnErrorSkip},
			},
			Variants: []domain.VariantSpec{{Name: "thumb", Width: 100, Height: 100, Format: "webp"}},
		},
		Data: []byte("raw-jpeg"),
	})
	if err != nil {
		t.Fatalf("expected skip step to succeed, got: %v", err)
	}
	if !bytes.Equal(proc.transformLog[0].data, []byte("raw-jpeg")) {
		t.Fatalf("expected previous data restored after skip, got %q", proc.transformLog[0].data)
	}

	// on_error=fail (default) aborts pipeline
	_, err = svc.Preview(context.Background(), pipeline.PreviewInput{
		Preset: domain.PresetConfig{
			Steps: []domain.AssetStep{
				{ID: "s1", Type: "fail_step", Enabled: true},
			},
			Variants: []domain.VariantSpec{{Name: "thumb", Width: 100, Height: 100, Format: "webp"}},
		},
		Data: []byte("raw-jpeg"),
	})
	if !errors.Is(err, domain.ErrUnprocessableImage) {
		t.Fatalf("err = %v, want ErrUnprocessableImage", err)
	}

	// timeout_ms cancels slow step
	_, err = svc.Preview(context.Background(), pipeline.PreviewInput{
		Preset: domain.PresetConfig{
			Steps: []domain.AssetStep{
				{ID: "s1", Type: "slow_step", Enabled: true, TimeoutMS: 15},
			},
			Variants: []domain.VariantSpec{{Name: "thumb", Width: 100, Height: 100, Format: "webp"}},
		},
		Data: []byte("raw-jpeg"),
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}

	// unknown step type fails by default
	_, err = svc.Preview(context.Background(), pipeline.PreviewInput{
		Preset: domain.PresetConfig{
			Steps: []domain.AssetStep{
				{ID: "s1", Type: "missing_type", Enabled: true},
			},
			Variants: []domain.VariantSpec{{Name: "thumb", Width: 100, Height: 100, Format: "webp"}},
		},
		Data: []byte("raw-jpeg"),
	})
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}

	// ensure time import is used cleanly
	_ = time.Millisecond
}
