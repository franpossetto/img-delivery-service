package sqlite

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/crypto"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/storage"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const maxKeysPerApp = 2

type keyEntry struct {
	hash  [32]byte
	appID string
}

// Store implements domain.ConfigAdminStore backed by SQLite in WAL mode
// with an in-memory read-through cache for hot-path request lookups.
type Store struct {
	db     *sql.DB
	cipher *crypto.Cipher

	mu   sync.RWMutex
	apps map[string]domain.AppConfig
	keys []keyEntry
}

// Open opens (or creates) a SQLite database at dbPath, enables WAL mode,
// applies the schema, and loads the in-memory config snapshot.
func Open(dbPath string, cipher *crypto.Cipher) (*Store, error) {
	if cipher == nil {
		return nil, fmt.Errorf("%w: master key cipher is required for sqlite store", domain.ErrInvalidConfig)
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create sqlite directory: %w", err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	s := &Store{
		db:     db,
		cipher: cipher,
		apps:   make(map[string]domain.AppConfig),
	}
	if err := s.reload(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite database.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func initSchema(db *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return fmt.Errorf("sqlite pragma %q: %w", p, err)
		}
	}

	const schema = `
CREATE TABLE IF NOT EXISTS storage_connections (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	provider TEXT NOT NULL,
	endpoint TEXT NOT NULL DEFAULT '',
	region TEXT NOT NULL DEFAULT '',
	bucket TEXT NOT NULL DEFAULT '',
	public_base_url TEXT NOT NULL DEFAULT '',
	local_root TEXT NOT NULL DEFAULT '',
	access_key_enc TEXT NOT NULL DEFAULT '',
	secret_key_enc TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS apps (
	id TEXT PRIMARY KEY,
	connection_id TEXT NOT NULL REFERENCES storage_connections(id) ON DELETE RESTRICT,
	bucket_override TEXT NOT NULL DEFAULT '',
	prefix TEXT NOT NULL,
	public_base_url_override TEXT NOT NULL DEFAULT '',
	requests_per_minute INTEGER NOT NULL DEFAULT 0,
	burst INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS api_keys (
	id TEXT PRIMARY KEY,
	app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
	label TEXT NOT NULL DEFAULT '',
	key_hash BLOB NOT NULL UNIQUE,
	key_prefix TEXT NOT NULL,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS presets (
	app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	keep_original INTEGER NOT NULL DEFAULT 0,
	variants_json TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	PRIMARY KEY (app_id, name)
);
`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("init sqlite schema: %w", err)
	}
	return nil
}

// ResolveAppByKeyHash resolves an app config in constant time from the in-memory snapshot.
func (s *Store) ResolveAppByKeyHash(hash [32]byte) (domain.AppConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, entry := range s.keys {
		if subtle.ConstantTimeCompare(entry.hash[:], hash[:]) == 1 {
			app, ok := s.apps[entry.appID]
			return app, ok
		}
	}
	return domain.AppConfig{}, false
}

// GetPreset returns a named preset for an app from the in-memory snapshot.
func (s *Store) GetPreset(appID, presetName string) (domain.PresetConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	app, ok := s.apps[appID]
	if !ok {
		return domain.PresetConfig{}, false
	}
	preset, ok := app.Presets[presetName]
	return preset, ok
}

func (s *Store) reload(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.connection_id,
		       CASE WHEN a.bucket_override != '' THEN a.bucket_override ELSE c.bucket END,
		       a.prefix,
		       CASE WHEN a.public_base_url_override != '' THEN a.public_base_url_override ELSE c.public_base_url END,
		       a.requests_per_minute, a.burst
		FROM apps a
		JOIN storage_connections c ON c.id = a.connection_id
	`)
	if err != nil {
		return fmt.Errorf("reload apps: %w", err)
	}
	defer rows.Close()

	apps := make(map[string]domain.AppConfig)
	for rows.Next() {
		var app domain.AppConfig
		if err := rows.Scan(
			&app.ID,
			&app.Storage.ConnectionID,
			&app.Storage.Bucket,
			&app.Storage.Prefix,
			&app.Storage.PublicBaseURL,
			&app.RateLimit.RequestsPerMinute,
			&app.RateLimit.Burst,
		); err != nil {
			return fmt.Errorf("scan app: %w", err)
		}
		app.Presets = make(map[string]domain.PresetConfig)
		apps[app.ID] = app
	}
	if err := rows.Err(); err != nil {
		return err
	}

	presetRows, err := s.db.QueryContext(ctx, `SELECT app_id, name, keep_original, variants_json FROM presets`)
	if err != nil {
		return fmt.Errorf("reload presets: %w", err)
	}
	defer presetRows.Close()

	for presetRows.Next() {
		var (
			appID, name, variantsJSON string
			keepOrig                  int
		)
		if err := presetRows.Scan(&appID, &name, &keepOrig, &variantsJSON); err != nil {
			return fmt.Errorf("scan preset: %w", err)
		}
		app, ok := apps[appID]
		if !ok {
			continue
		}
		var variants []domain.VariantSpec
		if err := json.Unmarshal([]byte(variantsJSON), &variants); err != nil {
			return fmt.Errorf("unmarshal preset %q/%q: %w", appID, name, err)
		}
		app.Presets[name] = domain.PresetConfig{
			KeepOriginal: keepOrig != 0,
			Variants:     variants,
		}
		apps[appID] = app
	}
	if err := presetRows.Err(); err != nil {
		return err
	}

	keyRows, err := s.db.QueryContext(ctx, `SELECT app_id, key_hash FROM api_keys`)
	if err != nil {
		return fmt.Errorf("reload keys: %w", err)
	}
	defer keyRows.Close()

	var keys []keyEntry
	for keyRows.Next() {
		var (
			appID   string
			hashRaw []byte
		)
		if err := keyRows.Scan(&appID, &hashRaw); err != nil {
			return fmt.Errorf("scan key: %w", err)
		}
		if len(hashRaw) != 32 {
			continue
		}
		var sum [32]byte
		copy(sum[:], hashRaw)
		keys = append(keys, keyEntry{hash: sum, appID: appID})
		if app, ok := apps[appID]; ok {
			app.APIKeyHashes = append(app.APIKeyHashes, hex.EncodeToString(hashRaw))
			apps[appID] = app
		}
	}
	if err := keyRows.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	s.apps = apps
	s.keys = keys
	s.mu.Unlock()
	return nil
}

// --- Storage Connections ---

func (s *Store) ListConnections(ctx context.Context) ([]domain.StorageConnection, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, provider, endpoint, region, bucket, public_base_url, local_root,
		       access_key_enc, secret_key_enc, created_at, updated_at
		FROM storage_connections ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.StorageConnection
	for rows.Next() {
		c, err := scanConnection(rows, s.cipher)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetConnection(ctx context.Context, id string) (domain.StorageConnection, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, provider, endpoint, region, bucket, public_base_url, local_root,
		       access_key_enc, secret_key_enc, created_at, updated_at
		FROM storage_connections WHERE id = ?
	`, id)
	c, err := scanConnection(row, s.cipher)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.StorageConnection{}, fmt.Errorf("%w: connection %q", domain.ErrNotFound, id)
	}
	return c, err
}

func (s *Store) CreateConnection(ctx context.Context, conn domain.StorageConnection) (domain.StorageConnection, error) {
	if err := storage.NormalizeAndValidateConnection(&conn); err != nil {
		return domain.StorageConnection{}, err
	}
	if conn.ID == "" {
		conn.ID = uuid.NewString()
	} else if !config.ValidateSegment(conn.ID) {
		return domain.StorageConnection{}, fmt.Errorf("%w: invalid connection id %q", domain.ErrInvalidConfig, conn.ID)
	}

	akEnc, err := s.cipher.Encrypt(conn.AccessKeyID)
	if err != nil {
		return domain.StorageConnection{}, err
	}
	skEnc, err := s.cipher.Encrypt(conn.SecretAccessKey)
	if err != nil {
		return domain.StorageConnection{}, err
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO storage_connections
		(id, name, provider, endpoint, region, bucket, public_base_url, local_root, access_key_enc, secret_key_enc, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, conn.ID, conn.Name, conn.Provider, conn.Endpoint, conn.Region, conn.Bucket, conn.PublicBaseURL, conn.LocalRoot, akEnc, skEnc, now, now)
	if err != nil {
		if isUniqueErr(err) {
			return domain.StorageConnection{}, fmt.Errorf("%w: connection name or id already exists", domain.ErrConflict)
		}
		return domain.StorageConnection{}, err
	}
	return s.GetConnection(ctx, conn.ID)
}

func (s *Store) UpdateConnection(ctx context.Context, conn domain.StorageConnection) (domain.StorageConnection, error) {
	existing, err := s.GetConnection(ctx, conn.ID)
	if err != nil {
		return domain.StorageConnection{}, err
	}

	if strings.TrimSpace(conn.AccessKeyID) == "" {
		conn.AccessKeyID = existing.AccessKeyID
	}
	if strings.TrimSpace(conn.SecretAccessKey) == "" {
		conn.SecretAccessKey = existing.SecretAccessKey
	}
	if err := storage.NormalizeAndValidateConnection(&conn); err != nil {
		return domain.StorageConnection{}, err
	}

	akEnc, err := s.cipher.Encrypt(conn.AccessKeyID)
	if err != nil {
		return domain.StorageConnection{}, err
	}
	skEnc, err := s.cipher.Encrypt(conn.SecretAccessKey)
	if err != nil {
		return domain.StorageConnection{}, err
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		UPDATE storage_connections
		SET name = ?, provider = ?, endpoint = ?, region = ?, bucket = ?, public_base_url = ?, local_root = ?,
		    access_key_enc = ?, secret_key_enc = ?, updated_at = ?
		WHERE id = ?
	`, conn.Name, conn.Provider, conn.Endpoint, conn.Region, conn.Bucket, conn.PublicBaseURL, conn.LocalRoot, akEnc, skEnc, now, conn.ID)
	if err != nil {
		if isUniqueErr(err) {
			return domain.StorageConnection{}, fmt.Errorf("%w: connection name already exists", domain.ErrConflict)
		}
		return domain.StorageConnection{}, err
	}
	if err := s.reload(ctx); err != nil {
		return domain.StorageConnection{}, err
	}
	return s.GetConnection(ctx, conn.ID)
}

func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM apps WHERE connection_id = ?`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("%w: connection %q is still referenced by %d app(s)", domain.ErrConflict, id, count)
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM storage_connections WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: connection %q", domain.ErrNotFound, id)
	}
	return nil
}

// --- Apps ---

func (s *Store) ListApps(ctx context.Context) ([]domain.AppConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]domain.AppConfig, 0, len(s.apps))
	for _, app := range s.apps {
		out = append(out, app)
	}
	slices.SortFunc(out, func(a, b domain.AppConfig) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *Store) GetApp(ctx context.Context, id string) (domain.AppConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	app, ok := s.apps[id]
	if !ok {
		return domain.AppConfig{}, fmt.Errorf("%w: app %q", domain.ErrNotFound, id)
	}
	return app, nil
}

func (s *Store) validateAppForWrite(ctx context.Context, app *domain.AppConfig, checkID bool) error {
	if checkID && !config.ValidateSegment(app.ID) {
		return fmt.Errorf("%w: invalid app id %q", domain.ErrInvalidConfig, app.ID)
	}
	app.Storage.ConnectionID = strings.TrimSpace(app.Storage.ConnectionID)
	app.Storage.Bucket = strings.TrimSpace(app.Storage.Bucket)
	app.Storage.Prefix = strings.TrimSpace(app.Storage.Prefix)
	app.Storage.PublicBaseURL = strings.TrimSpace(app.Storage.PublicBaseURL)

	if !config.ValidateSegment(app.Storage.Prefix) {
		return fmt.Errorf("%w: invalid storage prefix %q", domain.ErrInvalidConfig, app.Storage.Prefix)
	}
	if app.RateLimit.RequestsPerMinute < 0 || app.RateLimit.Burst < 0 {
		return fmt.Errorf("%w: rate_limit values must be >= 0", domain.ErrInvalidConfig)
	}

	conn, err := s.GetConnection(ctx, app.Storage.ConnectionID)
	if err != nil {
		return err
	}
	effectiveBucket := app.Storage.Bucket
	if effectiveBucket == "" {
		effectiveBucket = conn.Bucket
	}
	if conn.Provider != "local" && effectiveBucket == "" {
		return fmt.Errorf("%w: storage bucket is required on connection or app", domain.ErrInvalidConfig)
	}
	if conn.Provider == "local" && effectiveBucket != "" && !config.ValidateSegment(effectiveBucket) {
		return fmt.Errorf("%w: invalid local storage bucket %q", domain.ErrInvalidConfig, effectiveBucket)
	}
	return nil
}

func (s *Store) CreateApp(ctx context.Context, app domain.AppConfig) (domain.AppConfig, error) {
	if err := s.validateAppForWrite(ctx, &app, true); err != nil {
		return domain.AppConfig{}, err
	}

	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO apps (id, connection_id, bucket_override, prefix, public_base_url_override, requests_per_minute, burst, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, app.ID, app.Storage.ConnectionID, app.Storage.Bucket, app.Storage.Prefix, app.Storage.PublicBaseURL, app.RateLimit.RequestsPerMinute, app.RateLimit.Burst, now, now)
	if err != nil {
		if isUniqueErr(err) {
			return domain.AppConfig{}, fmt.Errorf("%w: app %q already exists", domain.ErrConflict, app.ID)
		}
		return domain.AppConfig{}, err
	}
	if err := s.reload(ctx); err != nil {
		return domain.AppConfig{}, err
	}
	return s.GetApp(ctx, app.ID)
}

func (s *Store) UpdateApp(ctx context.Context, app domain.AppConfig) (domain.AppConfig, error) {
	if err := s.validateAppForWrite(ctx, &app, false); err != nil {
		return domain.AppConfig{}, err
	}

	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		UPDATE apps
		SET connection_id = ?, bucket_override = ?, prefix = ?, public_base_url_override = ?,
		    requests_per_minute = ?, burst = ?, updated_at = ?
		WHERE id = ?
	`, app.Storage.ConnectionID, app.Storage.Bucket, app.Storage.Prefix, app.Storage.PublicBaseURL, app.RateLimit.RequestsPerMinute, app.RateLimit.Burst, now, app.ID)
	if err != nil {
		return domain.AppConfig{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.AppConfig{}, fmt.Errorf("%w: app %q", domain.ErrNotFound, app.ID)
	}
	if err := s.reload(ctx); err != nil {
		return domain.AppConfig{}, err
	}
	return s.GetApp(ctx, app.ID)
}

func (s *Store) DeleteApp(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM apps WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: app %q", domain.ErrNotFound, id)
	}
	return s.reload(ctx)
}

// --- API Keys ---

func (s *Store) ListAPIKeys(ctx context.Context, appID string) ([]domain.APIKeyInfo, error) {
	if _, err := s.GetApp(ctx, appID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, app_id, label, key_prefix, created_at
		FROM api_keys WHERE app_id = ? ORDER BY created_at ASC
	`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.APIKeyInfo
	for rows.Next() {
		var k domain.APIKeyInfo
		if err := rows.Scan(&k.ID, &k.AppID, &k.Label, &k.KeyPrefix, &k.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) AddAPIKey(ctx context.Context, appID, label string, keyHash [32]byte, keyPrefix string) (domain.APIKeyInfo, error) {
	if _, err := s.GetApp(ctx, appID); err != nil {
		return domain.APIKeyInfo{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.APIKeyInfo{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM api_keys WHERE app_id = ?`, appID).Scan(&count); err != nil {
		return domain.APIKeyInfo{}, err
	}
	if count >= maxKeysPerApp {
		return domain.APIKeyInfo{}, fmt.Errorf("%w: app %q already has %d active keys (delete one to rotate)", domain.ErrConflict, appID, maxKeysPerApp)
	}

	info := domain.APIKeyInfo{
		ID:        uuid.NewString(),
		AppID:     appID,
		Label:     label,
		KeyPrefix: keyPrefix,
		CreatedAt: time.Now().UTC(),
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO api_keys (id, app_id, label, key_hash, key_prefix, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, info.ID, info.AppID, info.Label, keyHash[:], info.KeyPrefix, info.CreatedAt); err != nil {
		if isUniqueErr(err) {
			return domain.APIKeyInfo{}, fmt.Errorf("%w: api key already exists", domain.ErrConflict)
		}
		return domain.APIKeyInfo{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.APIKeyInfo{}, err
	}
	if err := s.reload(ctx); err != nil {
		return domain.APIKeyInfo{}, err
	}
	return info, nil
}

func (s *Store) DeleteAPIKey(ctx context.Context, appID, keyID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_keys WHERE app_id = ? AND id = ?`, appID, keyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: api key %q", domain.ErrNotFound, keyID)
	}
	return s.reload(ctx)
}

// --- Presets ---

func (s *Store) UpsertPreset(ctx context.Context, appID, name string, preset domain.PresetConfig) error {
	if _, err := s.GetApp(ctx, appID); err != nil {
		return err
	}
	if !config.ValidateSegment(name) {
		return fmt.Errorf("%w: invalid preset name %q", domain.ErrInvalidConfig, name)
	}
	if err := config.ValidatePreset(preset); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidConfig, err)
	}
	variantsJSON, err := json.Marshal(preset.Variants)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	keepOrig := 0
	if preset.KeepOriginal {
		keepOrig = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO presets (app_id, name, keep_original, variants_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_id, name) DO UPDATE SET
			keep_original = excluded.keep_original,
			variants_json = excluded.variants_json,
			updated_at = excluded.updated_at
	`, appID, name, keepOrig, string(variantsJSON), now, now)
	if err != nil {
		return err
	}
	return s.reload(ctx)
}

func (s *Store) DeletePreset(ctx context.Context, appID, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM presets WHERE app_id = ? AND name = ?`, appID, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: preset %q", domain.ErrNotFound, name)
	}
	return s.reload(ctx)
}

func (s *Store) ImportPresets(ctx context.Context, appID string, presets map[string]domain.PresetConfig, replace bool) error {
	if _, err := s.GetApp(ctx, appID); err != nil {
		return err
	}
	for name, p := range presets {
		if !config.ValidateSegment(name) {
			return fmt.Errorf("%w: invalid preset name %q", domain.ErrInvalidConfig, name)
		}
		if err := config.ValidatePreset(p); err != nil {
			return fmt.Errorf("%w: preset %q: %v", domain.ErrInvalidConfig, name, err)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if replace {
		if _, err := tx.ExecContext(ctx, `DELETE FROM presets WHERE app_id = ?`, appID); err != nil {
			return err
		}
	}

	now := time.Now().UTC()
	for name, p := range presets {
		variantsJSON, err := json.Marshal(p.Variants)
		if err != nil {
			return err
		}
		keepOrig := 0
		if p.KeepOriginal {
			keepOrig = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO presets (app_id, name, keep_original, variants_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(app_id, name) DO UPDATE SET
				keep_original = excluded.keep_original,
				variants_json = excluded.variants_json,
				updated_at = excluded.updated_at
		`, appID, name, keepOrig, string(variantsJSON), now, now); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	return s.reload(ctx)
}

func (s *Store) ExportPresets(ctx context.Context, appID string) (map[string]domain.PresetConfig, error) {
	app, err := s.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.PresetConfig, len(app.Presets))
	for k, v := range app.Presets {
		out[k] = v
	}
	return out, nil
}

// --- Helpers ---

type scanner interface {
	Scan(dest ...any) error
}

func scanConnection(row scanner, cipher *crypto.Cipher) (domain.StorageConnection, error) {
	var (
		c            domain.StorageConnection
		akEnc, skEnc string
	)
	if err := row.Scan(
		&c.ID, &c.Name, &c.Provider, &c.Endpoint, &c.Region, &c.Bucket,
		&c.PublicBaseURL, &c.LocalRoot, &akEnc, &skEnc, &c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return domain.StorageConnection{}, err
	}
	if akEnc != "" {
		ak, err := cipher.Decrypt(akEnc)
		if err != nil {
			return domain.StorageConnection{}, fmt.Errorf("decrypt access key for %q: %w", c.ID, err)
		}
		c.AccessKeyID = ak
	}
	if skEnc != "" {
		sk, err := cipher.Decrypt(skEnc)
		if err != nil {
			return domain.StorageConnection{}, fmt.Errorf("decrypt secret key for %q: %w", c.ID, err)
		}
		c.SecretAccessKey = sk
	}
	c.HasCredentials = c.AccessKeyID != "" && c.SecretAccessKey != ""
	return c, nil
}

func isUniqueErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed")
}
