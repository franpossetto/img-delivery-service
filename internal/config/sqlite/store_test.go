package sqlite_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/franpossetto/img-delivery-service/internal/config/sqlite"
	"github.com/franpossetto/img-delivery-service/internal/crypto"
	"github.com/franpossetto/img-delivery-service/internal/domain"
)

func testCipher(t *testing.T) *crypto.Cipher {
	t.Helper()
	c, err := crypto.NewCipher(bytes.Repeat([]byte{0x1a}, 32))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	return c
}

func TestSQLiteStorePersistenceAndEncryption(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "img-delivery.db")
	cipher := testCipher(t)

	store, err := sqlite.Open(dbPath, cipher)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	conn, err := store.CreateConnection(ctx, domain.StorageConnection{
		ID:              "conn-r2",
		Name:            "Primary R2",
		Provider:        "r2",
		Endpoint:        "https://account.r2.cloudflarestorage.com",
		Region:          "auto",
		Bucket:          "media-bucket",
		PublicBaseURL:   "https://cdn.example.com",
		AccessKeyID:     "AKIA_TEST_KEY",
		SecretAccessKey: "SECRET_TEST_VALUE",
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	if !conn.HasCredentials || conn.AccessKeyID != "AKIA_TEST_KEY" {
		t.Fatalf("unexpected connection credentials state: %+v", conn)
	}

	// Verify credentials are encrypted at rest in SQLite.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("raw sql.Open: %v", err)
	}
	defer rawDB.Close()
	var akEnc, skEnc string
	if err := rawDB.QueryRow(`SELECT access_key_enc, secret_key_enc FROM storage_connections WHERE id = ?`, conn.ID).Scan(&akEnc, &skEnc); err != nil {
		t.Fatalf("raw query: %v", err)
	}
	if akEnc == "AKIA_TEST_KEY" || skEnc == "SECRET_TEST_VALUE" {
		t.Fatalf("credentials stored in plaintext!")
	}

	app, err := store.CreateApp(ctx, domain.AppConfig{
		ID: "app-a",
		Storage: domain.StorageConfig{
			ConnectionID: conn.ID,
			Prefix:       "app-a",
		},
		RateLimit: domain.RateLimitConfig{RequestsPerMinute: 120, Burst: 20},
	})
	if err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	if app.Storage.Bucket != "media-bucket" || app.Storage.PublicBaseURL != "https://cdn.example.com" {
		t.Fatalf("expected inherited bucket and public_base_url, got %+v", app.Storage)
	}

	// Deleting a referenced connection must fail with ErrConflict.
	if err := store.DeleteConnection(ctx, conn.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting referenced connection, got %v", err)
	}

	// Add 2 API keys; 3rd must fail with ErrConflict.
	sum1 := sha256.Sum256([]byte("secret-key-1"))
	sum2 := sha256.Sum256([]byte("secret-key-2"))
	sum3 := sha256.Sum256([]byte("secret-key-3"))

	k1, err := store.AddAPIKey(ctx, "app-a", "primary", sum1, "img_1...")
	if err != nil {
		t.Fatalf("AddAPIKey 1: %v", err)
	}
	if _, err := store.AddAPIKey(ctx, "app-a", "secondary", sum2, "img_2..."); err != nil {
		t.Fatalf("AddAPIKey 2: %v", err)
	}
	if _, err := store.AddAPIKey(ctx, "app-a", "third", sum3, "img_3..."); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for 3rd key, got %v", err)
	}

	// Upsert preset and import/export.
	if err := store.UpsertPreset(ctx, "app-a", "thumb", domain.PresetConfig{
		Variants: []domain.VariantSpec{{
			Name:    "sm",
			Width:   320,
			Fit:     "cover",
			Format:  "webp",
			Quality: 80,
		}},
	}); err != nil {
		t.Fatalf("UpsertPreset: %v", err)
	}

	// Close and reopen to verify persistence on disk.
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := sqlite.Open(dbPath, cipher)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	resolved, ok := reopened.ResolveAppByKeyHash(sum1)
	if !ok || resolved.ID != "app-a" {
		t.Fatalf("ResolveAppByKeyHash failed after reopen: ok=%v app=%+v", ok, resolved)
	}
	preset, ok := reopened.GetPreset("app-a", "thumb")
	if !ok || len(preset.Variants) != 1 || preset.Variants[0].Name != "sm" {
		t.Fatalf("GetPreset failed after reopen: ok=%v preset=%+v", ok, preset)
	}

	// Rotate key 1 out.
	if err := reopened.DeleteAPIKey(ctx, "app-a", k1.ID); err != nil {
		t.Fatalf("DeleteAPIKey: %v", err)
	}
	if _, ok := reopened.ResolveAppByKeyHash(sum1); ok {
		t.Fatalf("deleted key 1 still resolved")
	}
	if _, ok := reopened.ResolveAppByKeyHash(sum2); !ok {
		t.Fatalf("key 2 should still resolve")
	}
}
