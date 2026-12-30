package local

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

// Uploader implements domain.StorageUploader and domain.ConnectionTester on the local filesystem.
type Uploader struct {
	root string
}

// New constructs a local filesystem Uploader rooted at root.
func New(root string) (*Uploader, error) {
	cleaned := filepath.Clean(strings.TrimSpace(root))
	if cleaned == "" || cleaned == "." {
		return nil, fmt.Errorf("%w: local_root is required", domain.ErrInvalidConfig)
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("resolve local_root: %w", err)
	}
	return &Uploader{root: abs}, nil
}

func (u *Uploader) resolvePath(bucket, key string) (string, error) {
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		bucket = "default"
	}
	if bucket == "." || bucket == ".." || strings.ContainsAny(bucket, `/\`) {
		return "", fmt.Errorf("%w: unsafe storage bucket %q", domain.ErrInvalidConfig, bucket)
	}
	base := filepath.Join(u.root, bucket)
	relBase, err := filepath.Rel(u.root, base)
	if err != nil || relBase == "." || relBase == ".." || strings.HasPrefix(relBase, ".."+string(filepath.Separator)) || filepath.IsAbs(relBase) {
		return "", fmt.Errorf("%w: unsafe storage bucket %q", domain.ErrInvalidConfig, bucket)
	}

	target := filepath.Join(base, filepath.FromSlash(key))
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: unsafe storage path %q", domain.ErrInvalidConfig, key)
	}
	return target, nil
}

// Upload writes an object to disk under root/bucket/key.
func (u *Uploader) Upload(ctx context.Context, obj domain.UploadObject) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if obj.Key == "" {
		return fmt.Errorf("%w: key is required", domain.ErrStorageUpload)
	}
	target, err := u.resolvePath(obj.Bucket, obj.Key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("%w: mkdir: %v", domain.ErrStorageUpload, err)
	}
	if err := os.WriteFile(target, obj.Data, 0o640); err != nil {
		return fmt.Errorf("%w: write file: %v", domain.ErrStorageUpload, err)
	}
	return nil
}

// DeleteBatch removes the specified keys from disk.
func (u *Uploader) DeleteBatch(ctx context.Context, bucket string, keys []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var firstErr error
	for _, k := range keys {
		target, err := u.resolvePath(bucket, k)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = fmt.Errorf("remove %q: %w", k, err)
		}
	}
	return firstErr
}

// DeletePrefix removes all files under the given prefix directory.
func (u *Uploader) DeletePrefix(ctx context.Context, bucket, prefix string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if prefix == "" {
		return 0, nil
	}
	dir, err := u.resolvePath(bucket, prefix)
	if err != nil {
		return 0, err
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return 0, nil
	}
	count := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr == nil && !d.IsDir() {
			count++
		}
		return nil
	})
	if err := os.RemoveAll(dir); err != nil {
		return 0, fmt.Errorf("%w: remove prefix: %v", domain.ErrStorageUpload, err)
	}
	return count, nil
}

// TestConnection verifies that the root/bucket directory is writable.
func (u *Uploader) TestConnection(ctx context.Context, bucket string, dryWrite bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := u.resolvePath(bucket, ".img-delivery-healthcheck")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return fmt.Errorf("%w: mkdir: %v", domain.ErrStorageUpload, err)
	}
	if !dryWrite {
		return nil
	}
	if err := os.WriteFile(dir, []byte("ok"), 0o640); err != nil {
		return fmt.Errorf("%w: write probe: %v", domain.ErrStorageUpload, err)
	}
	return os.Remove(dir)
}
