package local

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

func TestLocalUploaderCRUD(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	u, err := New(root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if err := u.TestConnection(ctx, "assets", true); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}

	key1 := "app-a/asset-1/thumb.webp"
	key2 := "app-a/asset-1/card.webp"
	for _, k := range []string{key1, key2} {
		if err := u.Upload(ctx, domain.UploadObject{
			Bucket: "assets",
			Key:    k,
			Data:   []byte("data"),
		}); err != nil {
			t.Fatalf("Upload %s: %v", k, err)
		}
	}

	if _, err := os.Stat(filepath.Join(root, "assets", filepath.FromSlash(key1))); err != nil {
		t.Fatalf("uploaded file missing: %v", err)
	}

	deleted, err := u.DeletePrefix(ctx, "assets", "app-a/asset-1/")
	if err != nil {
		t.Fatalf("DeletePrefix: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}

	// Path traversal via key or bucket, and root/bucket deletion via "." or "/", must be rejected.
	if err := u.Upload(ctx, domain.UploadObject{
		Bucket: "assets",
		Key:    "../../escape.txt",
		Data:   []byte("bad"),
	}); err == nil {
		t.Fatalf("expected error on key path traversal")
	}
	if err := u.Upload(ctx, domain.UploadObject{
		Bucket: "../../escape-bucket",
		Key:    "file.txt",
		Data:   []byte("bad"),
	}); err == nil {
		t.Fatalf("expected error on bucket path traversal")
	}
	if _, err := u.DeletePrefix(ctx, "assets", "/"); err == nil {
		t.Fatalf("expected error on root prefix deletion")
	}
}
