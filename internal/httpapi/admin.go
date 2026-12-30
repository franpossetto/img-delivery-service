package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/storage"
	"gopkg.in/yaml.v3"
)

func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/admin/providers", s.adminAuth(s.handleAdminListProviders))
	mux.HandleFunc("GET /v1/admin/metrics", s.adminAuth(s.handleAdminListMetrics))

	mux.HandleFunc("GET /v1/admin/connections", s.adminStoreAuth(s.handleAdminListConnections))
	mux.HandleFunc("POST /v1/admin/connections", s.adminStoreAuth(s.handleAdminCreateConnection))
	mux.HandleFunc("PUT /v1/admin/connections/{id}", s.adminStoreAuth(s.handleAdminUpdateConnection))
	mux.HandleFunc("DELETE /v1/admin/connections/{id}", s.adminStoreAuth(s.handleAdminDeleteConnection))
	mux.HandleFunc("POST /v1/admin/connections/test", s.adminAuth(s.handleAdminTestUnsavedConnection))
	mux.HandleFunc("POST /v1/admin/connections/{id}/test", s.adminStoreAuth(s.handleAdminTestConnection))

	mux.HandleFunc("GET /v1/admin/apps", s.adminStoreAuth(s.handleAdminListApps))
	mux.HandleFunc("POST /v1/admin/apps", s.adminStoreAuth(s.handleAdminCreateApp))
	mux.HandleFunc("PUT /v1/admin/apps/{id}", s.adminStoreAuth(s.handleAdminUpdateApp))
	mux.HandleFunc("DELETE /v1/admin/apps/{id}", s.adminStoreAuth(s.handleAdminDeleteApp))

	mux.HandleFunc("GET /v1/admin/apps/{id}/keys", s.adminStoreAuth(s.handleAdminListKeys))
	mux.HandleFunc("POST /v1/admin/apps/{id}/keys", s.adminStoreAuth(s.handleAdminCreateKey))
	mux.HandleFunc("DELETE /v1/admin/apps/{id}/keys/{key_id}", s.adminStoreAuth(s.handleAdminDeleteKey))

	mux.HandleFunc("PUT /v1/admin/apps/{id}/presets/{name}", s.adminStoreAuth(s.handleAdminUpsertPreset))
	mux.HandleFunc("DELETE /v1/admin/apps/{id}/presets/{name}", s.adminStoreAuth(s.handleAdminDeletePreset))
	mux.HandleFunc("POST /v1/admin/apps/{id}/presets/import", s.adminStoreAuth(s.handleAdminImportPresets))
	mux.HandleFunc("GET /v1/admin/apps/{id}/presets/export", s.adminStoreAuth(s.handleAdminExportPresets))
}

func (s *Server) adminAuth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reqID := resolveRequestID(r, w)
		if s.adminToken == "" {
			writeError(w, http.StatusServiceUnavailable, "ADMIN_DISABLED", "Admin API is disabled (ADMIN_TOKEN is not configured)", reqID)
			return
		}
		token, ok := extractBearerToken(r.Header.Get("Authorization"))
		if !ok || subtle.ConstantTimeCompare([]byte(token), []byte(s.adminToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid Admin Bearer token", reqID)
			return
		}
		next(w, r, reqID)
	}
}

func (s *Server) adminStoreAuth(next func(http.ResponseWriter, *http.Request, string, domain.ConfigAdminStore)) http.HandlerFunc {
	return s.adminAuth(func(w http.ResponseWriter, r *http.Request, reqID string) {
		adminStore, ok := s.cfgStore.(domain.ConfigAdminStore)
		if !ok {
			writeError(w, http.StatusNotImplemented, "ADMIN_READONLY", "Dynamic config mutations require STORAGE_DRIVER=sqlite", reqID)
			return
		}
		next(w, r, reqID, adminStore)
	})
}

func (s *Server) handleAdminListProviders(w http.ResponseWriter, _ *http.Request, reqID string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"providers":  storage.ProviderProfiles(),
	})
}

type connectionRequest struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	PublicBaseURL   string `json:"public_base_url"`
	LocalRoot       string `json:"local_root"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	DryWrite        bool   `json:"dry_write"`
}

func (c connectionRequest) toDomain(id string) domain.StorageConnection {
	if id == "" {
		id = c.ID
	}
	return domain.StorageConnection{
		ID:              strings.TrimSpace(id),
		Name:            strings.TrimSpace(c.Name),
		Provider:        strings.ToLower(strings.TrimSpace(c.Provider)),
		Endpoint:        strings.TrimSpace(c.Endpoint),
		Region:          strings.TrimSpace(c.Region),
		Bucket:          strings.TrimSpace(c.Bucket),
		PublicBaseURL:   strings.TrimSpace(c.PublicBaseURL),
		LocalRoot:       strings.TrimSpace(c.LocalRoot),
		AccessKeyID:     strings.TrimSpace(c.AccessKeyID),
		SecretAccessKey: strings.TrimSpace(c.SecretAccessKey),
	}
}

func (s *Server) handleAdminListConnections(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	conns, err := store.ListConnections(r.Context())
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	if conns == nil {
		conns = []domain.StorageConnection{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":  reqID,
		"connections": conns,
	})
}

func (s *Server) handleAdminCreateConnection(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var body connectionRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	conn := body.toDomain("")
	if !storage.IsSupportedProvider(conn.Provider) {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Unsupported storage provider", reqID)
		return
	}
	created, err := store.CreateConnection(r.Context(), conn)
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"request_id": reqID,
		"connection": created,
	})
}

func (s *Server) handleAdminUpdateConnection(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var body connectionRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	conn := body.toDomain(r.PathValue("id"))
	if !storage.IsSupportedProvider(conn.Provider) {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Unsupported storage provider", reqID)
		return
	}
	updated, err := store.UpdateConnection(r.Context(), conn)
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"connection": updated,
	})
}

func (s *Server) handleAdminDeleteConnection(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	if err := store.DeleteConnection(r.Context(), r.PathValue("id")); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"deleted":    true,
	})
}

func (s *Server) handleAdminTestUnsavedConnection(w http.ResponseWriter, r *http.Request, reqID string) {
	var body connectionRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	conn := body.toDomain("")
	if conn.ID != "" && (conn.AccessKeyID == "" || conn.SecretAccessKey == "") {
		if adminStore, ok := s.cfgStore.(domain.ConfigAdminStore); ok {
			if existing, err := adminStore.GetConnection(r.Context(), conn.ID); err == nil {
				if conn.AccessKeyID == "" {
					conn.AccessKeyID = existing.AccessKeyID
				}
				if conn.SecretAccessKey == "" {
					conn.SecretAccessKey = existing.SecretAccessKey
				}
			}
		}
	}
	if err := storage.NormalizeAndValidateConnection(&conn); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	dryWrite := body.DryWrite || r.URL.Query().Get("dry_write") == "true"
	if err := storage.TestConnection(r.Context(), conn, dryWrite); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"ok":         true,
	})
}

func (s *Server) handleAdminTestConnection(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	conn, err := store.GetConnection(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	dryWrite := r.URL.Query().Get("dry_write") == "true"
	if err := storage.TestConnection(r.Context(), conn, dryWrite); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"ok":         true,
	})
}

type appRequest struct {
	ID        string                 `json:"id"`
	Storage   domain.StorageConfig   `json:"storage"`
	RateLimit domain.RateLimitConfig `json:"rate_limit"`
}

func (s *Server) handleAdminListApps(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	apps, err := store.ListApps(r.Context())
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"apps":       apps,
	})
}

func (s *Server) handleAdminCreateApp(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var body appRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	created, err := store.CreateApp(r.Context(), domain.AppConfig{
		ID:        strings.TrimSpace(body.ID),
		Storage:   body.Storage,
		RateLimit: body.RateLimit,
	})
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"request_id": reqID,
		"app":        created,
	})
}

func (s *Server) handleAdminUpdateApp(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var body appRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	updated, err := store.UpdateApp(r.Context(), domain.AppConfig{
		ID:        r.PathValue("id"),
		Storage:   body.Storage,
		RateLimit: body.RateLimit,
	})
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"app":        updated,
	})
}

func (s *Server) handleAdminDeleteApp(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	appID := r.PathValue("id")
	if err := store.DeleteApp(r.Context(), appID); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	s.evictLimiter(appID)
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"deleted":    true,
	})
}

func (s *Server) handleAdminListKeys(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	keys, err := store.ListAPIKeys(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	if keys == nil {
		keys = []domain.APIKeyInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"keys":       keys,
	})
}

func (s *Server) handleAdminCreateKey(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var body struct {
		Label string `json:"label"`
	}
	if err := decodeJSONBody(r, &body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}

	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to generate API key", reqID)
		return
	}
	plaintext := "img_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plaintext))
	prefix := plaintext[:12] + "..."

	info, err := store.AddAPIKey(r.Context(), r.PathValue("id"), strings.TrimSpace(body.Label), sum, prefix)
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"request_id": reqID,
		"key":        info,
		"token":      plaintext,
	})
}

func (s *Server) handleAdminDeleteKey(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	if err := store.DeleteAPIKey(r.Context(), r.PathValue("id"), r.PathValue("key_id")); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"deleted":    true,
	})
}

func (s *Server) handleAdminUpsertPreset(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	var preset domain.PresetConfig
	if err := decodeJSONBody(r, &preset); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
		return
	}
	appID := r.PathValue("id")
	name := r.PathValue("name")
	if err := store.UpsertPreset(r.Context(), appID, name, preset); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"name":       name,
		"preset":     preset,
	})
}

func (s *Server) handleAdminDeletePreset(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	if err := store.DeletePreset(r.Context(), r.PathValue("id"), r.PathValue("name")); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"deleted":    true,
	})
}

func (s *Server) handleAdminImportPresets(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Failed to read request body", reqID)
		return
	}
	var doc struct {
		Replace bool                           `yaml:"replace" json:"replace"`
		Presets map[string]domain.PresetConfig `yaml:"presets" json:"presets"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid YAML/JSON presets payload", reqID)
		return
	}
	if len(doc.Presets) == 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "presets must not be empty", reqID)
		return
	}
	replace := doc.Replace || r.URL.Query().Get("replace") == "true"
	if err := store.ImportPresets(r.Context(), r.PathValue("id"), doc.Presets, replace); err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"imported":   len(doc.Presets),
	})
}

func (s *Server) handleAdminExportPresets(w http.ResponseWriter, r *http.Request, reqID string, store domain.ConfigAdminStore) {
	presets, err := store.ExportPresets(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAdminError(w, err, reqID)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, http.StatusOK, map[string]any{
			"request_id": reqID,
			"presets":    presets,
		})
		return
	}
	out, err := yaml.Marshal(map[string]any{"presets": presets})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to encode YAML", reqID)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func decodeJSONBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data after JSON payload")
	}
	return nil
}

func writeAdminError(w http.ResponseWriter, err error, reqID string) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), reqID)
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, "CONFLICT", err.Error(), reqID)
	case errors.Is(err, domain.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error(), reqID)
	case errors.Is(err, domain.ErrStorageUpload):
		writeError(w, http.StatusUnprocessableEntity, "STORAGE_CONNECTION_FAILED", err.Error(), reqID)
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal error", reqID)
	}
}
