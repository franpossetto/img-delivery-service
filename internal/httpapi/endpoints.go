package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

type listPresetsResponse struct {
	RequestID string                         `json:"request_id"`
	AppID     string                         `json:"app_id"`
	Presets   map[string]domain.PresetConfig `json:"presets"`
}

type previewResponse struct {
	RequestID  string                    `json:"request_id"`
	AppID      string                    `json:"app_id"`
	Preset     string                    `json:"preset,omitempty"`
	DurationMS int64                     `json:"duration_ms"`
	ProcessMS  int64                     `json:"process_ms"`
	Source     domain.ImageMeta          `json:"source"`
	Variants   []pipeline.PreviewVariant `json:"variants"`
}

type deleteAssetResponse struct {
	RequestID    string `json:"request_id"`
	AppID        string `json:"app_id"`
	AssetID      string `json:"asset_id"`
	DeletedCount int    `json:"deleted_count"`
}

func (s *Server) authenticateAndRateLimit(w http.ResponseWriter, r *http.Request, reqID string) (domain.AppConfig, bool) {
	app, ok := s.authenticate(r)
	if !ok {
		s.logRequest(reqID, "", "", http.StatusUnauthorized, 0, 0, 0, 0, 0)
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid Bearer API key", reqID)
		return domain.AppConfig{}, false
	}
	if !s.allowRate(app) {
		w.Header().Set("Retry-After", "1")
		s.logRequest(reqID, app.ID, "", http.StatusTooManyRequests, 0, 0, 0, 0, 0)
		writeError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Rate limit exceeded for application", reqID)
		return domain.AppConfig{}, false
	}
	return app, true
}

func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)
	app, ok := s.authenticateAndRateLimit(w, r, reqID)
	if !ok {
		return
	}

	presets := app.Presets
	if presets == nil {
		presets = map[string]domain.PresetConfig{}
	}

	s.logRequest(reqID, app.ID, "", http.StatusOK, 0, 0, 0, 0, len(presets))
	writeJSON(w, http.StatusOK, listPresetsResponse{
		RequestID: reqID,
		AppID:     app.ID,
		Presets:   presets,
	})
}

type preparedImageRequest struct {
	app         domain.AppConfig
	presetLabel string
	preset      domain.PresetConfig
	assetID     string
	pathPrefix  string
	fileBytes   []byte
}

func (s *Server) prepareImageRequest(w http.ResponseWriter, r *http.Request, reqID string) (preparedImageRequest, func(), bool) {
	app, ok := s.authenticateAndRateLimit(w, r, reqID)
	if !ok {
		return preparedImageRequest{}, nil, false
	}

	if r.ContentLength > domain.MaxUploadBytes {
		s.logRequest(reqID, app.ID, "", http.StatusRequestEntityTooLarge, 0, 0, 0, 0, 0)
		writeError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit", reqID)
		return preparedImageRequest{}, nil, false
	}

	acquired, err := s.acquireSlot(r.Context())
	if err != nil {
		s.logRequest(reqID, app.ID, "", http.StatusGatewayTimeout, 0, 0, 0, 0, 0)
		writeError(w, http.StatusGatewayTimeout, "PROCESSING_TIMEOUT", "Request cancelled while waiting for capacity", reqID)
		return preparedImageRequest{}, nil, false
	}
	if !acquired {
		w.Header().Set("Retry-After", "1")
		s.logRequest(reqID, app.ID, "", http.StatusServiceUnavailable, 0, 0, 0, 0, 0)
		writeError(w, http.StatusServiceUnavailable, "SERVICE_OVERLOADED", "Server is busy; retry shortly", reqID)
		return preparedImageRequest{}, nil, false
	}

	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(defaultUploadReadTimeout))
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes)

	fields, fileBytes, status, code, msg := parseMultipartUpload(r)
	_ = rc.SetReadDeadline(time.Time{})
	if status != 0 {
		s.releaseSlot()
		s.logRequest(reqID, app.ID, fields.preset, status, 0, 0, 0, len(fileBytes), 0)
		writeError(w, status, code, msg, reqID)
		return preparedImageRequest{}, nil, false
	}

	presetLabel, preset, status, code, msg := s.resolvePresetConfig(app.ID, fields)
	if status != 0 {
		s.releaseSlot()
		s.logRequest(reqID, app.ID, presetLabel, status, 0, 0, 0, len(fileBytes), 0)
		writeError(w, status, code, msg, reqID)
		return preparedImageRequest{}, nil, false
	}

	if s.pipeline == nil {
		s.releaseSlot()
		s.logRequest(reqID, app.ID, presetLabel, http.StatusInternalServerError, 0, 0, 0, len(fileBytes), 0)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Image pipeline is not configured", reqID)
		return preparedImageRequest{}, nil, false
	}

	return preparedImageRequest{
		app:         app,
		presetLabel: presetLabel,
		preset:      preset,
		assetID:     fields.assetID,
		pathPrefix:  fields.pathPrefix,
		fileBytes:   fileBytes,
	}, s.releaseSlot, true
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)

	prepared, release, ok := s.prepareImageRequest(w, r, reqID)
	if !ok {
		return
	}
	defer release()

	procCtx, cancel := context.WithTimeout(r.Context(), defaultProcessingTimeout)
	defer cancel()

	res, err := s.pipeline.Preview(procCtx, pipeline.PreviewInput{
		Preset: prepared.preset,
		Data:   prepared.fileBytes,
	})
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logRequest(reqID, prepared.app.ID, prepared.presetLabel, errStatus, 0, 0, 0, len(prepared.fileBytes), 0)
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	s.logRequest(reqID, prepared.app.ID, prepared.presetLabel, http.StatusOK, res.ProcessMS, 0, res.DurationMS, len(prepared.fileBytes), len(res.Variants))
	writeJSON(w, http.StatusOK, previewResponse{
		RequestID:  reqID,
		AppID:      prepared.app.ID,
		Preset:     prepared.presetLabel,
		DurationMS: res.DurationMS,
		ProcessMS:  res.ProcessMS,
		Source:     res.Source,
		Variants:   res.Variants,
	})
}

func (s *Server) handleDeleteAsset(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)
	app, ok := s.authenticateAndRateLimit(w, r, reqID)
	if !ok {
		return
	}

	assetID := strings.TrimSpace(r.PathValue("asset_id"))
	if !assetIDRe.MatchString(assetID) {
		s.logRequest(reqID, app.ID, "", http.StatusBadRequest, 0, 0, 0, 0, 0)
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid asset_id format", reqID)
		return
	}

	pathPrefix := strings.TrimSpace(r.URL.Query().Get("path_prefix"))
	if pathPrefix != "" && !isValidPathPrefix(pathPrefix) {
		s.logRequest(reqID, app.ID, "", http.StatusBadRequest, 0, 0, 0, 0, 0)
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid path_prefix format", reqID)
		return
	}

	if s.pipeline == nil {
		s.logRequest(reqID, app.ID, "", http.StatusInternalServerError, 0, 0, 0, 0, 0)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Image pipeline is not configured", reqID)
		return
	}

	delCtx, cancel := context.WithTimeout(r.Context(), defaultProcessingTimeout)
	defer cancel()

	deleted, err := s.pipeline.DeleteAsset(delCtx, app, pathPrefix, assetID)
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logRequest(reqID, app.ID, "", errStatus, 0, 0, 0, 0, 0)
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	s.logRequest(reqID, app.ID, "", http.StatusOK, 0, 0, 0, 0, deleted)
	writeJSON(w, http.StatusOK, deleteAssetResponse{
		RequestID:    reqID,
		AppID:        app.ID,
		AssetID:      assetID,
		DeletedCount: deleted,
	})
}
