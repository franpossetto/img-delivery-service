package storage

import (
	"fmt"
	"slices"
	"strings"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

// ProviderProfile describes a supported storage backend and its guided form fields.
type ProviderProfile struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"` // "s3" or "local"
	DefaultRegion string   `json:"default_region,omitempty"`
	EndpointHint  string   `json:"endpoint_hint,omitempty"`
	Required      []string `json:"required_fields"`
	Optional      []string `json:"optional_fields"`
}

// ProviderProfiles returns the catalog of supported storage provider templates.
func ProviderProfiles() []ProviderProfile {
	return []ProviderProfile{
		{
			ID:            "r2",
			Name:          "Cloudflare R2",
			Kind:          "s3",
			DefaultRegion: "auto",
			EndpointHint:  "https://<account_id>.r2.cloudflarestorage.com",
			Required:      []string{"name", "endpoint", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"region", "public_base_url"},
		},
		{
			ID:            "s3",
			Name:          "AWS S3",
			Kind:          "s3",
			DefaultRegion: "us-east-1",
			EndpointHint:  "Leave empty for standard AWS S3",
			Required:      []string{"name", "region", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"endpoint", "public_base_url"},
		},
		{
			ID:            "supabase",
			Name:          "Supabase Storage (S3)",
			Kind:          "s3",
			DefaultRegion: "us-east-1",
			EndpointHint:  "https://<project_ref>.supabase.co/storage/v1/s3",
			Required:      []string{"name", "endpoint", "region", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"public_base_url"},
		},
		{
			ID:            "b2",
			Name:          "Backblaze B2",
			Kind:          "s3",
			DefaultRegion: "us-west-004",
			EndpointHint:  "https://s3.<region>.backblazeb2.com",
			Required:      []string{"name", "endpoint", "region", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"public_base_url"},
		},
		{
			ID:            "spaces",
			Name:          "DigitalOcean Spaces",
			Kind:          "s3",
			DefaultRegion: "nyc3",
			EndpointHint:  "https://<region>.digitaloceanspaces.com",
			Required:      []string{"name", "endpoint", "region", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"public_base_url"},
		},
		{
			ID:            "minio",
			Name:          "MinIO / Custom S3",
			Kind:          "s3",
			DefaultRegion: "us-east-1",
			EndpointHint:  "http://minio:9000",
			Required:      []string{"name", "endpoint", "bucket", "access_key_id", "secret_access_key"},
			Optional:      []string{"region", "public_base_url"},
		},
		{
			ID:       "local",
			Name:     "Local Filesystem",
			Kind:     "local",
			Required: []string{"name", "local_root"},
			Optional: []string{"bucket", "public_base_url"},
		},
	}
}

// LookupProvider returns the ProviderProfile for providerID if supported.
func LookupProvider(providerID string) (ProviderProfile, bool) {
	for _, p := range ProviderProfiles() {
		if p.ID == providerID {
			return p, true
		}
	}
	return ProviderProfile{}, false
}

// IsSupportedProvider reports whether providerID is in the catalog.
func IsSupportedProvider(providerID string) bool {
	_, ok := LookupProvider(providerID)
	return ok
}

// NormalizeAndValidateConnection applies provider defaults and validates required connection fields.
func NormalizeAndValidateConnection(conn *domain.StorageConnection) error {
	conn.Name = strings.TrimSpace(conn.Name)
	conn.Provider = strings.ToLower(strings.TrimSpace(conn.Provider))
	conn.Endpoint = strings.TrimSpace(conn.Endpoint)
	conn.Region = strings.TrimSpace(conn.Region)
	conn.Bucket = strings.TrimSpace(conn.Bucket)
	conn.PublicBaseURL = strings.TrimSpace(conn.PublicBaseURL)
	conn.LocalRoot = strings.TrimSpace(conn.LocalRoot)
	conn.AccessKeyID = strings.TrimSpace(conn.AccessKeyID)
	conn.SecretAccessKey = strings.TrimSpace(conn.SecretAccessKey)

	if conn.Name == "" {
		return fmt.Errorf("%w: connection name is required", domain.ErrInvalidConfig)
	}
	profile, ok := LookupProvider(conn.Provider)
	if !ok {
		return fmt.Errorf("%w: unsupported storage provider %q", domain.ErrInvalidConfig, conn.Provider)
	}
	if conn.Region == "" && profile.DefaultRegion != "" {
		conn.Region = profile.DefaultRegion
	}

	switch profile.Kind {
	case "local":
		if conn.LocalRoot == "" {
			return fmt.Errorf("%w: local_root is required for local provider", domain.ErrInvalidConfig)
		}
	case "s3":
		if slices.Contains(profile.Required, "endpoint") && conn.Endpoint == "" {
			return fmt.Errorf("%w: endpoint is required for provider %q", domain.ErrInvalidConfig, conn.Provider)
		}
		if conn.AccessKeyID == "" || conn.SecretAccessKey == "" {
			return fmt.Errorf("%w: access_key_id and secret_access_key are required for provider %q", domain.ErrInvalidConfig, conn.Provider)
		}
	}
	return nil
}
