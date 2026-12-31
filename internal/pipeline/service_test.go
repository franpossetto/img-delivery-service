package pipeline_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

type mockProcessor struct {
	probeErr     error
	transformErr error
	probeCalls   int
	order        []string
	mu           sync.Mutex
}

func (m *mockProcessor) Probe(_ context.Context, _ []byte) (domain.ImageMeta, error) {
	m.mu.Lock()
	m.probeCalls++
	m.mu.Unlock()
	if m.probeErr != nil {
		return domain.ImageMeta{}, m.probeErr
	}
	return domain.ImageMeta{Format: "jpeg", Width: 1000, Height: 800}, nil
}

func (m *mockProcessor) Transform(_ context.Context, _ []byte, _ domain.ImageMeta, spec domain.VariantSpec) (domain.EncodedVariant, error) {
	if m.transformErr != nil {
		return domain.EncodedVariant{}, m.transformErr
	}
	m.mu.Lock()
	m.order = append(m.order, spec.Name)
	m.mu.Unlock()

	fmtOut := spec.Format
	if fmtOut == "original" {
		fmtOut = "jpeg"
	}
	payload := []byte("encoded-" + spec.Name)
	return domain.EncodedVariant{
		Name:      spec.Name,
		Format:    fmtOut,
		Width:     spec.Width,
		Height:    spec.Height,
		Data:      payload,
		SizeBytes: len(payload),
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

func TestPipelineTransformWithoutStorage(t *testing.T) {
	proc := &mockProcessor{}
	svc := pipeline.New(proc, nil)

	res, err := svc.Transform(context.Background(), pipeline.TransformInput{
		Preset: domain.PresetConfig{
			KeepOriginal: true,
			Variants: []domain.VariantSpec{
				{Name: "thumb", Width: 400, Height: 300, Format: "webp"},
			},
		},
		Data: []byte("raw-jpeg"),
	})
	if err != nil {
		t.Fatalf("Transform() unexpected error: %v", err)
	}
	if proc.probeCalls != 1 {
		t.Fatalf("probeCalls = %d, want 1", proc.probeCalls)
	}
	if res.Source.Format != "jpeg" || res.Source.Width != 1000 {
		t.Fatalf("unexpected source meta: %+v", res.Source)
	}
	if len(res.Variants) != 2 {
		t.Fatalf("variants len = %d, want 2", len(res.Variants))
	}
	if res.Variants[0].ContentType != "image/webp" || string(res.Variants[0].Data) != "encoded-thumb" {
		t.Fatalf("unexpected first variant: %+v", res.Variants[0])
	}
	if res.Variants[1].Name != "original" || res.Variants[1].ContentType != "image/jpeg" {
		t.Fatalf("unexpected second variant: %+v", res.Variants[1])
	}
}

func TestPipelineProcessAndUploadSuccess(t *testing.T) {
	proc := &mockProcessor{}
	store := &mockUploader{}
	svc := pipeline.New(proc, store)

	res, err := svc.ProcessAndUpload(context.Background(), pipeline.UploadInput{
		Target: pipeline.StorageTarget{
			Bucket:        "media-assets",
			Prefix:        "uploads",
			PublicBaseURL: "https://cdn.example.com/",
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
		t.Fatalf("ProcessAndUpload() unexpected error: %v", err)
	}

	if proc.probeCalls != 1 {
		t.Fatalf("probeCalls = %d, want 1", proc.probeCalls)
	}
	if len(res.Variants) != 3 {
		t.Fatalf("variants len = %d, want 3", len(res.Variants))
	}
	wantKeys := []string{
		"uploads/catalog/42/asset-123/thumb.webp",
		"uploads/catalog/42/asset-123/hero.avif",
		"uploads/catalog/42/asset-123/original.jpeg",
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
		failKey:    "uploads/asset-1/hero.avif",
		waitForKey: "uploads/asset-1/thumb.webp",
	}
	svc := pipeline.New(proc, store)

	_, err := svc.ProcessAndUpload(context.Background(), pipeline.UploadInput{
		Target: pipeline.StorageTarget{
			Bucket: "media-assets",
			Prefix: "uploads",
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
	if len(store.deletedKeys) != 1 || store.deletedKeys[0] != "uploads/asset-1/thumb.webp" {
		t.Fatalf("deletedKeys = %v, want [uploads/asset-1/thumb.webp]", store.deletedKeys)
	}
}
