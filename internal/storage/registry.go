package storage

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/storage/local"
	"github.com/franpossetto/img-delivery-service/internal/storage/s3"
)

// ConnectionStore looks up storage connections by ID.
type ConnectionStore interface {
	GetConnection(ctx context.Context, id string) (domain.StorageConnection, error)
}

type cachedUploader struct {
	updatedAt time.Time
	uploader  domain.StorageUploader
}

// Registry resolves and caches per-connection StorageUploader instances.
type Registry struct {
	store ConnectionStore

	mu    sync.RWMutex
	cache map[string]cachedUploader
}

// NewRegistry constructs a dynamic Registry backed by store.
func NewRegistry(store ConnectionStore) *Registry {
	return &Registry{
		store: store,
		cache: make(map[string]cachedUploader),
	}
}

// ResolveUploader returns a cached or newly constructed StorageUploader for app.
func (r *Registry) ResolveUploader(ctx context.Context, app domain.AppConfig) (domain.StorageUploader, error) {
	connID := app.Storage.ConnectionID
	if connID == "" {
		return nil, fmt.Errorf("%w: app %q has no storage connection_id", domain.ErrInvalidConfig, app.ID)
	}
	conn, err := r.store.GetConnection(ctx, connID)
	if err != nil {
		return nil, err
	}

	r.mu.RLock()
	if entry, ok := r.cache[connID]; ok && entry.updatedAt.Equal(conn.UpdatedAt) {
		r.mu.RUnlock()
		return entry.uploader, nil
	}
	r.mu.RUnlock()

	uploader, err := NewUploaderForConnection(ctx, conn)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	r.cache[connID] = cachedUploader{updatedAt: conn.UpdatedAt, uploader: uploader}
	r.mu.Unlock()
	return uploader, nil
}

// NewUploaderForConnection builds a StorageUploader directly from a StorageConnection.
func NewUploaderForConnection(ctx context.Context, conn domain.StorageConnection) (domain.StorageUploader, error) {
	switch conn.Provider {
	case "local":
		return local.New(conn.LocalRoot)
	case "r2", "s3", "supabase", "b2", "spaces", "minio":
		return s3.NewFromConfig(ctx, s3.Config{
			Endpoint:        conn.Endpoint,
			Region:          conn.Region,
			AccessKeyID:     conn.AccessKeyID,
			SecretAccessKey: conn.SecretAccessKey,
		})
	default:
		return nil, fmt.Errorf("%w: unsupported storage provider %q", domain.ErrInvalidConfig, conn.Provider)
	}
}

// TestConnection builds an uploader for conn and runs TestConnection.
func TestConnection(ctx context.Context, conn domain.StorageConnection, dryWrite bool) error {
	uploader, err := NewUploaderForConnection(ctx, conn)
	if err != nil {
		return err
	}
	tester, ok := uploader.(domain.ConnectionTester)
	if !ok {
		return fmt.Errorf("%w: provider %q does not support connection testing", domain.ErrNotImplemented, conn.Provider)
	}
	bucket := conn.Bucket
	if bucket == "" && conn.Provider == "local" {
		bucket = "default"
	}
	return tester.TestConnection(ctx, bucket, dryWrite)
}

// StaticResolver always returns a single fixed StorageUploader (used in V1 env mode).
type StaticResolver struct {
	Uploader domain.StorageUploader
}

// ResolveUploader returns the static uploader.
func (s StaticResolver) ResolveUploader(_ context.Context, _ domain.AppConfig) (domain.StorageUploader, error) {
	if s.Uploader == nil {
		return nil, fmt.Errorf("%w: storage uploader is not configured", domain.ErrStorageUpload)
	}
	return s.Uploader, nil
}
