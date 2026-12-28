package s3

import (
	"bytes"
	"context"
	"fmt"
	"os"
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
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// Config holds S3/R2 connection settings.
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

// LoadConfigFromEnv reads S3/R2 configuration from environment variables.
func LoadConfigFromEnv() (Config, error) {
	accessKey := strings.TrimSpace(os.Getenv("S3_ACCESS_KEY_ID"))
	if accessKey == "" {
		return Config{}, fmt.Errorf("%w: S3_ACCESS_KEY_ID is required", domain.ErrInvalidConfig)
	}
	secretKey := strings.TrimSpace(os.Getenv("S3_SECRET_ACCESS_KEY"))
	if secretKey == "" {
		return Config{}, fmt.Errorf("%w: S3_SECRET_ACCESS_KEY is required", domain.ErrInvalidConfig)
	}

	region := strings.TrimSpace(os.Getenv("S3_REGION"))
	if region == "" {
		region = "auto"
	}

	return Config{
		Endpoint:        strings.TrimSpace(os.Getenv("S3_ENDPOINT")),
		Region:          region,
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
	}, nil
}

// NewFromEnv constructs an Uploader from S3_* environment variables.
func NewFromEnv(ctx context.Context) (*Uploader, error) {
	cfg, err := LoadConfigFromEnv()
	if err != nil {
		return nil, err
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(
		ctx,
		awsconfig.WithRegion(cfg.Region),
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

// DeletePrefix lists and deletes all objects under the given prefix in batches.
func (u *Uploader) DeletePrefix(ctx context.Context, bucket, prefix string) (int, error) {
	if u.client == nil {
		return 0, fmt.Errorf("%w: s3 client is not configured", domain.ErrStorageUpload)
	}
	if bucket == "" || prefix == "" {
		return 0, nil
	}

	var (
		deleted int
		token   *string
	)
	for {
		out, err := u.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return deleted, fmt.Errorf("%w: list prefix %q: %v", domain.ErrStorageUpload, prefix, err)
		}

		if len(out.Contents) > 0 {
			keys := make([]string, 0, len(out.Contents))
			for _, obj := range out.Contents {
				if k := aws.ToString(obj.Key); k != "" {
					keys = append(keys, k)
				}
			}
			if err := u.DeleteBatch(ctx, bucket, keys); err != nil {
				return deleted, err
			}
			deleted += len(keys)
		}

		if !aws.ToBool(out.IsTruncated) || out.NextContinuationToken == nil {
			break
		}
		token = out.NextContinuationToken
	}

	return deleted, nil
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
