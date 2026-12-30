package s3

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/franpossetto/img-delivery-service/internal/domain"
)

type mockClient struct {
	putInputs    []*s3.PutObjectInput
	putBodies    [][]byte
	putErr       error
	deleteInputs []*s3.DeleteObjectsInput
	deleteOut    *s3.DeleteObjectsOutput
	deleteErr    error
	listOut      *s3.ListObjectsV2Output
	listErr      error
	headErr      error
}

func (m *mockClient) PutObject(_ context.Context, params *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	m.putInputs = append(m.putInputs, params)
	if params.Body != nil {
		b, _ := io.ReadAll(params.Body)
		m.putBodies = append(m.putBodies, b)
	}
	if m.putErr != nil {
		return nil, m.putErr
	}
	return &s3.PutObjectOutput{}, nil
}

func (m *mockClient) DeleteObjects(_ context.Context, params *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	m.deleteInputs = append(m.deleteInputs, params)
	if m.deleteErr != nil {
		return nil, m.deleteErr
	}
	if m.deleteOut != nil {
		return m.deleteOut, nil
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func (m *mockClient) ListObjectsV2(_ context.Context, _ *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	if m.listOut != nil {
		return m.listOut, nil
	}
	return &s3.ListObjectsV2Output{}, nil
}

func (m *mockClient) HeadBucket(_ context.Context, _ *s3.HeadBucketInput, _ ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	if m.headErr != nil {
		return nil, m.headErr
	}
	return &s3.HeadBucketOutput{}, nil
}

func TestUploaderUpload(t *testing.T) {
	client := &mockClient{}
	uploader := New(client)

	err := uploader.Upload(context.Background(), domain.UploadObject{
		Bucket:       "media-assets",
		Key:          "app-a/asset/thumb.webp",
		Data:         []byte("webp-bytes"),
		ContentType:  "image/webp",
		CacheControl: domain.CacheControlImmutable,
	})
	if err != nil {
		t.Fatalf("Upload() unexpected error: %v", err)
	}
	if len(client.putInputs) != 1 {
		t.Fatalf("putInputs len = %d, want 1", len(client.putInputs))
	}
	in := client.putInputs[0]
	if aws.ToString(in.Bucket) != "media-assets" {
		t.Fatalf("bucket = %q, want media-assets", aws.ToString(in.Bucket))
	}
	if aws.ToString(in.Key) != "app-a/asset/thumb.webp" {
		t.Fatalf("key = %q, want app-a/asset/thumb.webp", aws.ToString(in.Key))
	}
	if aws.ToString(in.ContentType) != "image/webp" {
		t.Fatalf("content_type = %q, want image/webp", aws.ToString(in.ContentType))
	}
	if aws.ToString(in.CacheControl) != domain.CacheControlImmutable {
		t.Fatalf("cache_control = %q, want %q", aws.ToString(in.CacheControl), domain.CacheControlImmutable)
	}
	if string(client.putBodies[0]) != "webp-bytes" {
		t.Fatalf("body = %q, want webp-bytes", string(client.putBodies[0]))
	}
}

func TestUploaderUploadError(t *testing.T) {
	client := &mockClient{putErr: errors.New("network down")}
	uploader := New(client)

	err := uploader.Upload(context.Background(), domain.UploadObject{
		Bucket: "media-assets",
		Key:    "app-a/asset/thumb.webp",
		Data:   []byte("x"),
	})
	if !errors.Is(err, domain.ErrStorageUpload) {
		t.Fatalf("err = %v, want ErrStorageUpload", err)
	}
}

func TestUploaderDeleteBatch(t *testing.T) {
	t.Run("empty keys is noop", func(t *testing.T) {
		client := &mockClient{}
		uploader := New(client)
		if err := uploader.DeleteBatch(context.Background(), "media-assets", nil); err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(client.deleteInputs) != 0 {
			t.Fatalf("expected 0 delete calls, got %d", len(client.deleteInputs))
		}
	})

	t.Run("reports partial delete error", func(t *testing.T) {
		client := &mockClient{
			deleteOut: &s3.DeleteObjectsOutput{
				Errors: []types.Error{{Key: aws.String("k1"), Message: aws.String("AccessDenied")}},
			},
		}
		uploader := New(client)
		err := uploader.DeleteBatch(context.Background(), "media-assets", []string{"k1", "k2"})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestLoadConfigFromEnv(t *testing.T) {
	t.Run("generic STORAGE_* variables", func(t *testing.T) {
		t.Setenv("STORAGE_ACCESS_KEY_ID", "ak-generic")
		t.Setenv("STORAGE_SECRET_ACCESS_KEY", "sk-generic")
		t.Setenv("STORAGE_ENDPOINT", "https://proj.supabase.co/storage/v1/s3")
		t.Setenv("STORAGE_REGION", "us-east-1")

		cfg, err := LoadConfigFromEnv()
		if err != nil {
			t.Fatalf("LoadConfigFromEnv() error: %v", err)
		}
		if cfg.Region != "us-east-1" {
			t.Fatalf("Region = %q, want us-east-1", cfg.Region)
		}
		if cfg.Endpoint != "https://proj.supabase.co/storage/v1/s3" {
			t.Fatalf("Endpoint = %q", cfg.Endpoint)
		}
		if cfg.AccessKeyID != "ak-generic" || cfg.SecretAccessKey != "sk-generic" {
			t.Fatalf("unexpected credentials")
		}
	})

	t.Run("legacy S3_* fallback", func(t *testing.T) {
		t.Setenv("STORAGE_ACCESS_KEY_ID", "")
		t.Setenv("STORAGE_SECRET_ACCESS_KEY", "")
		t.Setenv("STORAGE_ENDPOINT", "")
		t.Setenv("STORAGE_REGION", "")
		t.Setenv("S3_ACCESS_KEY_ID", "ak")
		t.Setenv("S3_SECRET_ACCESS_KEY", "sk")
		t.Setenv("S3_ENDPOINT", "https://example.r2.cloudflarestorage.com")
		t.Setenv("S3_REGION", "")

		cfg, err := LoadConfigFromEnv()
		if err != nil {
			t.Fatalf("LoadConfigFromEnv() error: %v", err)
		}
		if cfg.Region != "auto" {
			t.Fatalf("Region = %q, want auto", cfg.Region)
		}
		if cfg.Endpoint != "https://example.r2.cloudflarestorage.com" {
			t.Fatalf("Endpoint = %q", cfg.Endpoint)
		}
	})
}

func TestUploaderDeletePrefix(t *testing.T) {
	client := &mockClient{
		listOut: &s3.ListObjectsV2Output{
			Contents: []types.Object{
				{Key: aws.String("app-a/asset-1/thumb.webp")},
				{Key: aws.String("app-a/asset-1/hero.avif")},
			},
		},
	}
	uploader := New(client)

	deleted, err := uploader.DeletePrefix(context.Background(), "media-assets", "app-a/asset-1/")
	if err != nil {
		t.Fatalf("DeletePrefix() error: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}
	if len(client.deleteInputs) != 1 || len(client.deleteInputs[0].Delete.Objects) != 2 {
		t.Fatalf("unexpected deleteInputs: %+v", client.deleteInputs)
	}
}
