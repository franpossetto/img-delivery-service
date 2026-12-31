package s3

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/franpossetto/img-delivery-service/internal/domain"
)

const maxDeleteBatchSize = 1000

// Client defines the minimal S3 operations required by Uploader.
type Client interface {
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	DeleteObjects(ctx context.Context, params *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// Config holds S3-compatible connection settings.
type Config struct {
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

// Uploader implements domain.StorageUploader using aws-sdk-go-v2.
type Uploader struct {
	client Client
}

// NewFromConfig constructs an Uploader from an explicit Config.
func NewFromConfig(ctx context.Context, cfg Config) (*Uploader, error) {
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, fmt.Errorf("%w: STORAGE_ACCESS_KEY_ID and STORAGE_SECRET_ACCESS_KEY are required", domain.ErrInvalidConfig)
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "auto"
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(
		ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			o.UsePathStyle = true
		}
	})
	return New(client), nil
}

// New constructs an Uploader with the provided S3 client.
func New(client Client) *Uploader {
	return &Uploader{client: client}
}

// Upload writes a single object with Content-Type and Cache-Control headers.
func (u *Uploader) Upload(ctx context.Context, obj domain.UploadObject) error {
	if u.client == nil {
		return fmt.Errorf("%w: s3 client is not configured", domain.ErrStorageUpload)
	}
	if obj.Bucket == "" || obj.Key == "" {
		return fmt.Errorf("%w: bucket and key are required", domain.ErrStorageUpload)
	}

	input := &s3.PutObjectInput{
		Bucket: aws.String(obj.Bucket),
		Key:    aws.String(obj.Key),
		Body:   bytes.NewReader(obj.Data),
	}
	if obj.ContentType != "" {
		input.ContentType = aws.String(obj.ContentType)
	}
	if obj.CacheControl != "" {
		input.CacheControl = aws.String(obj.CacheControl)
	}

	if _, err := u.client.PutObject(ctx, input); err != nil {
		return fmt.Errorf("%w: put object %q: %v", domain.ErrStorageUpload, obj.Key, err)
	}
	return nil
}

// DeleteBatch performs best-effort deletion of keys in batches of up to 1000 objects.
func (u *Uploader) DeleteBatch(ctx context.Context, bucket string, keys []string) error {
	if u.client == nil {
		return fmt.Errorf("%w: s3 client is not configured", domain.ErrStorageUpload)
	}
	if bucket == "" || len(keys) == 0 {
		return nil
	}

	var firstErr error
	for start := 0; start < len(keys); start += maxDeleteBatchSize {
		end := min(start+maxDeleteBatchSize, len(keys))
		objects := make([]types.ObjectIdentifier, 0, end-start)
		for _, k := range keys[start:end] {
			objects = append(objects, types.ObjectIdentifier{Key: aws.String(k)})
		}

		out, err := u.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(bucket),
			Delete: &types.Delete{
				Objects: objects,
				Quiet:   aws.Bool(true),
			},
		})
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("delete objects: %w", err)
			continue
		}
		if out != nil && len(out.Errors) > 0 && firstErr == nil {
			firstErr = fmt.Errorf("delete object %q: %s", aws.ToString(out.Errors[0].Key), aws.ToString(out.Errors[0].Message))
		}
	}
	return firstErr
}
