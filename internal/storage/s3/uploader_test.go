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

func TestUploaderUpload(t *testing.T) {
	client := &mockClient{}
	uploader := New(client)

	err := uploader.Upload(context.Background(), domain.UploadObject{
		Bucket:       "media-assets",
		Key:          "uploads/asset/thumb.webp",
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
	if aws.ToString(in.Key) != "uploads/asset/thumb.webp" {
		t.Fatalf("key = %q, want uploads/asset/thumb.webp", aws.ToString(in.Key))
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
		Key:    "uploads/asset/thumb.webp",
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

func TestNewFromConfig(t *testing.T) {
	t.Run("valid config builds uploader", func(t *testing.T) {
		uploader, err := NewFromConfig(context.Background(), Config{
			Endpoint:        "https://example.r2.cloudflarestorage.com",
			AccessKeyID:     "ak-test",
			SecretAccessKey: "sk-test",
		})
		if err != nil {
			t.Fatalf("NewFromConfig() error: %v", err)
		}
		if uploader == nil {
			t.Fatal("expected non-nil uploader")
		}
	})

	t.Run("missing credentials fails", func(t *testing.T) {
		if _, err := NewFromConfig(context.Background(), Config{}); !errors.Is(err, domain.ErrInvalidConfig) {
			t.Fatalf("err = %v, want ErrInvalidConfig", err)
		}
	})
}
