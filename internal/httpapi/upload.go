package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

const maxFormFieldBytes = 1024

var (
	assetIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	segmentRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

type uploadResponse struct {
	RequestID  string                     `json:"request_id"`
	AppID      string                     `json:"app_id"`
	Preset     string                     `json:"preset"`
	AssetID    string                     `json:"asset_id"`
	DurationMS int64                      `json:"duration_ms"`
	Variants   []pipeline.UploadedVariant `json:"variants"`
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)

	app, ok := s.authenticate(r)
	if !ok {
		s.logRequest(reqID, "", "", http.StatusUnauthorized, 0, 0, 0, 0, 0)
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid Bearer API key", reqID)
		return
	}

	if !s.allowRate(app) {
		w.Header().Set("Retry-After", "1")
		s.logRequest(reqID, app.ID, "", http.StatusTooManyRequests, 0, 0, 0, 0, 0)
		writeError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Rate limit exceeded for application", reqID)
		return
	}

	acquired, err := s.acquireSlot(r.Context())
	if err != nil {
		s.logRequest(reqID, app.ID, "", http.StatusGatewayTimeout, 0, 0, 0, 0, 0)
		writeError(w, http.StatusGatewayTimeout, "PROCESSING_TIMEOUT", "Request cancelled while waiting for capacity", reqID)
		return
	}
	if !acquired {
		w.Header().Set("Retry-After", "1")
		s.logRequest(reqID, app.ID, "", http.StatusServiceUnavailable, 0, 0, 0, 0, 0)
		writeError(w, http.StatusServiceUnavailable, "SERVICE_OVERLOADED", "Server is busy; retry shortly", reqID)
		return
	}
	defer s.releaseSlot()

	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes)

	presetName, assetID, pathPrefix, fileBytes, status, code, msg := parseMultipartUpload(r)
	if status != 0 {
		s.logRequest(reqID, app.ID, presetName, status, 0, 0, 0, len(fileBytes), 0)
		writeError(w, status, code, msg, reqID)
		return
	}

	preset, ok := s.cfgStore.GetPreset(app.ID, presetName)
	if !ok {
		s.logRequest(reqID, app.ID, presetName, http.StatusNotFound, 0, 0, 0, len(fileBytes), 0)
		writeError(w, http.StatusNotFound, "PRESET_NOT_FOUND", "Preset not found for application", reqID)
		return
	}

	if s.pipeline == nil {
		s.logRequest(reqID, app.ID, presetName, http.StatusInternalServerError, 0, 0, 0, len(fileBytes), 0)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Image pipeline is not configured", reqID)
		return
	}

	procCtx, cancel := context.WithTimeout(r.Context(), defaultProcessingTimeout)
	defer cancel()

	res, err := s.pipeline.Process(procCtx, pipeline.ProcessInput{
		App:        app,
		Preset:     preset,
		AssetID:    assetID,
		PathPrefix: pathPrefix,
		Data:       fileBytes,
	})
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logRequest(reqID, app.ID, presetName, errStatus, 0, 0, 0, len(fileBytes), 0)
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	s.logRequest(reqID, app.ID, presetName, http.StatusOK, res.ProcessMS, res.UploadMS, res.DurationMS, len(fileBytes), len(res.Variants))
	writeJSON(w, http.StatusOK, uploadResponse{
		RequestID:  reqID,
		AppID:      app.ID,
		Preset:     presetName,
		AssetID:    assetID,
		DurationMS: res.DurationMS,
		Variants:   res.Variants,
	})
}

func parseMultipartUpload(r *http.Request) (preset, assetID, pathPrefix string, fileBytes []byte, status int, code, msg string) {
	mr, err := r.MultipartReader()
	if err != nil {
		return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Request must be multipart/form-data"
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return "", "", "", nil, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit"
			}
			return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Malformed multipart body"
		}

		name := part.FormName()
		switch name {
		case "preset":
			val, ok := readSmallField(part)
			_ = part.Close()
			if !ok {
				return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid preset field"
			}
			preset = strings.TrimSpace(val)
		case "asset_id":
			val, ok := readSmallField(part)
			_ = part.Close()
			if !ok {
				return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid asset_id field"
			}
			assetID = strings.TrimSpace(val)
		case "path_prefix":
			val, ok := readSmallField(part)
			_ = part.Close()
			if !ok {
				return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid path_prefix field"
			}
			pathPrefix = strings.TrimSpace(val)
		case "file":
			data, err := io.ReadAll(part)
			_ = part.Close()
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					return "", "", "", nil, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit"
				}
				return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Failed to read uploaded file"
			}
			fileBytes = data
		default:
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
		}
	}

	if preset == "" {
		return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Missing required field: preset"
	}
	if len(fileBytes) == 0 {
		return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Missing required field: file"
	}

	if assetID == "" {
		assetID = newUUIDv7()
	} else if !assetIDRe.MatchString(assetID) {
		return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid asset_id format"
	}

	if pathPrefix != "" && !isValidPathPrefix(pathPrefix) {
		return "", "", "", nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid path_prefix format"
	}

	return preset, assetID, pathPrefix, fileBytes, 0, "", ""
}

func readSmallField(r io.Reader) (string, bool) {
	b, err := io.ReadAll(io.LimitReader(r, maxFormFieldBytes+1))
	if err != nil || len(b) > maxFormFieldBytes {
		return "", false
	}
	return string(b), true
}

func isValidPathPrefix(p string) bool {
	if strings.ContainsRune(p, '\x00') || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		if !segmentRe.MatchString(seg) {
			return false
		}
	}
	return true
}

func mapPipelineError(err error) (int, string, string) {
	switch {
	case errors.Is(err, domain.ErrPayloadTooLarge):
		return http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit"
	case errors.Is(err, domain.ErrUnsupportedMediaType):
		return http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Unsupported image format; allowed: jpeg, png, webp, avif, gif"
	case errors.Is(err, domain.ErrUnprocessableImage):
		return http.StatusUnprocessableEntity, "UNPROCESSABLE_IMAGE", "Corrupt image or dimensions exceed 25 MP"
	case errors.Is(err, domain.ErrStorageUpload):
		return http.StatusBadGateway, "STORAGE_UPLOAD_FAILED", "Failed to upload variants to storage"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "PROCESSING_TIMEOUT", "Image processing timed out"
	default:
		return http.StatusInternalServerError, "INTERNAL_ERROR", "Internal processing error"
	}
}

func (s *Server) logRequest(reqID, appID, preset string, status int, processMS, uploadMS, totalMS int64, bytesIn, variants int) {
	s.logger.Info("http request",
		"request_id", reqID,
		"app_id", appID,
		"preset", preset,
		"status", status,
		"process_ms", processMS,
		"upload_ms", uploadMS,
		"total_ms", totalMS,
		"bytes_in", bytesIn,
		"variants", variants,
	)
}
