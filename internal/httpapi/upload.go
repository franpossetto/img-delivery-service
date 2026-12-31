package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

const (
	maxFormFieldBytes        = 1024
	maxVariantsFieldBytes    = 8192
	defaultUploadReadTimeout = 15 * time.Second
)

var assetIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type storageResponse struct {
	RequestID  string                     `json:"request_id"`
	Mode       string                     `json:"mode"`
	Preset     string                     `json:"preset,omitempty"`
	AssetID    string                     `json:"asset_id"`
	DurationMS int64                      `json:"duration_ms"`
	Variants   []pipeline.UploadedVariant `json:"variants"`
}

type inlineVariant struct {
	Name        string `json:"name"`
	Format      string `json:"format"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	SizeBytes   int    `json:"size_bytes"`
	ContentType string `json:"content_type"`
	DataBase64  string `json:"data_base64"`
}

type inlineResponse struct {
	RequestID  string           `json:"request_id"`
	Mode       string           `json:"mode"`
	Preset     string           `json:"preset,omitempty"`
	DurationMS int64            `json:"duration_ms"`
	ProcessMS  int64            `json:"process_ms"`
	Source     domain.ImageMeta `json:"source"`
	Variants   []inlineVariant  `json:"variants"`
}

type uploadFormFields struct {
	preset        string
	assetID       string
	pathPrefix    string
	variantsJSON  string
	keepOriginal  string
	format        string
	width         string
	height        string
	fit           string
	gravity       string
	quality       string
	effort        string
	stripMetadata string
	name          string
}

func (f uploadFormFields) hasSingleVariantFields() bool {
	return f.format != "" || f.width != "" || f.height != "" ||
		f.fit != "" || f.gravity != "" || f.quality != "" ||
		f.effort != "" || f.stripMetadata != "" || f.name != ""
}

func (f uploadFormFields) hasDynamicFields() bool {
	return f.variantsJSON != "" || f.keepOriginal != "" || f.hasSingleVariantFields()
}

func (s *Server) handleProcessImage(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)

	ac, ok := s.authenticate(w, r, reqID)
	if !ok {
		return
	}

	if r.ContentLength > domain.MaxUploadBytes {
		s.logRequest(r, requestLog{
			requestID: reqID,
			status:    http.StatusRequestEntityTooLarge,
			errorCode: "PAYLOAD_TOO_LARGE",
		})
		writeError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit", reqID)
		return
	}

	acquired, err := s.acquireSlot(r.Context())
	if err != nil {
		s.logRequest(r, requestLog{
			requestID: reqID,
			status:    http.StatusGatewayTimeout,
			errorCode: "PROCESSING_TIMEOUT",
		})
		writeError(w, http.StatusGatewayTimeout, "PROCESSING_TIMEOUT", "Request cancelled while waiting for capacity", reqID)
		return
	}
	if !acquired {
		w.Header().Set("Retry-After", "1")
		s.logRequest(r, requestLog{
			requestID: reqID,
			status:    http.StatusServiceUnavailable,
			errorCode: "SERVICE_OVERLOADED",
		})
		writeError(w, http.StatusServiceUnavailable, "SERVICE_OVERLOADED", "Server is busy; retry shortly", reqID)
		return
	}
	defer s.releaseSlot()

	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(defaultUploadReadTimeout))
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes)

	fields, fileBytes, status, code, msg := parseMultipartUpload(r)
	_ = rc.SetReadDeadline(time.Time{})
	if status != 0 {
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    fields.preset,
			status:    status,
			errorCode: code,
			bytesIn:   len(fileBytes),
		})
		writeError(w, status, code, msg, reqID)
		return
	}

	if status, code, msg := applyTokenConstraints(&fields, ac.claims); status != 0 {
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    fields.preset,
			status:    status,
			errorCode: code,
			bytesIn:   len(fileBytes),
		})
		writeError(w, status, code, msg, reqID)
		return
	}

	presetLabel, preset, status, code, msg := s.resolvePresetConfig(fields)
	if status != 0 {
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    presetLabel,
			status:    status,
			errorCode: code,
			bytesIn:   len(fileBytes),
		})
		writeError(w, status, code, msg, reqID)
		return
	}

	if s.pipeline == nil {
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    presetLabel,
			status:    http.StatusInternalServerError,
			errorCode: "INTERNAL_ERROR",
			bytesIn:   len(fileBytes),
		})
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Image pipeline is not configured", reqID)
		return
	}

	procCtx, cancel := context.WithTimeout(r.Context(), defaultProcessingTimeout)
	defer cancel()

	if s.cfg.Output.Mode == domain.OutputModeStorage {
		s.handleStorageOutput(procCtx, w, r, reqID, presetLabel, preset, fields, fileBytes)
		return
	}
	s.handleResponseOutput(procCtx, w, r, reqID, presetLabel, preset, fileBytes)
}

func (s *Server) handleResponseOutput(
	ctx context.Context,
	w http.ResponseWriter,
	r *http.Request,
	reqID, presetLabel string,
	preset domain.PresetConfig,
	fileBytes []byte,
) {
	res, err := s.pipeline.Transform(ctx, pipeline.TransformInput{
		Preset: preset,
		Data:   fileBytes,
	})
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    presetLabel,
			status:    errStatus,
			errorCode: errCode,
			bytesIn:   len(fileBytes),
		})
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	s.logRequest(r, requestLog{
		requestID: reqID,
		preset:    presetLabel,
		status:    http.StatusOK,
		processMS: res.ProcessMS,
		totalMS:   res.DurationMS,
		bytesIn:   len(fileBytes),
		variants:  len(res.Variants),
	})

	if len(res.Variants) == 1 && acceptsRawImage(r.Header.Get("Accept")) {
		v := res.Variants[0]
		w.Header().Set("Content-Type", v.ContentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(v.Data)))
		w.Header().Set("X-Image-Width", strconv.Itoa(v.Width))
		w.Header().Set("X-Image-Height", strconv.Itoa(v.Height))
		w.Header().Set("X-Image-Format", v.Format)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(v.Data)
		return
	}

	outVariants := make([]inlineVariant, 0, len(res.Variants))
	for _, v := range res.Variants {
		outVariants = append(outVariants, inlineVariant{
			Name:        v.Name,
			Format:      v.Format,
			Width:       v.Width,
			Height:      v.Height,
			SizeBytes:   v.SizeBytes,
			ContentType: v.ContentType,
			DataBase64:  base64.StdEncoding.EncodeToString(v.Data),
		})
	}

	writeJSON(w, http.StatusOK, inlineResponse{
		RequestID:  reqID,
		Mode:       domain.OutputModeResponse,
		Preset:     presetLabel,
		DurationMS: res.DurationMS,
		ProcessMS:  res.ProcessMS,
		Source:     res.Source,
		Variants:   outVariants,
	})
}

func (s *Server) handleStorageOutput(
	ctx context.Context,
	w http.ResponseWriter,
	r *http.Request,
	reqID, presetLabel string,
	preset domain.PresetConfig,
	fields uploadFormFields,
	fileBytes []byte,
) {
	res, err := s.pipeline.ProcessAndUpload(ctx, pipeline.UploadInput{
		Target: pipeline.StorageTarget{
			Bucket:        s.cfg.Output.Storage.Bucket,
			Prefix:        s.cfg.Output.Storage.Prefix,
			PublicBaseURL: s.cfg.Output.Storage.PublicBaseURL,
		},
		Preset:     preset,
		AssetID:    fields.assetID,
		PathPrefix: fields.pathPrefix,
		Data:       fileBytes,
	})
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logRequest(r, requestLog{
			requestID: reqID,
			preset:    presetLabel,
			status:    errStatus,
			errorCode: errCode,
			bytesIn:   len(fileBytes),
		})
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	s.logRequest(r, requestLog{
		requestID: reqID,
		preset:    presetLabel,
		status:    http.StatusOK,
		processMS: res.ProcessMS,
		uploadMS:  res.UploadMS,
		totalMS:   res.DurationMS,
		bytesIn:   len(fileBytes),
		variants:  len(res.Variants),
	})
	writeJSON(w, http.StatusOK, storageResponse{
		RequestID:  reqID,
		Mode:       domain.OutputModeStorage,
		Preset:     presetLabel,
		AssetID:    fields.assetID,
		DurationMS: res.DurationMS,
		Variants:   res.Variants,
	})
}

func applyTokenConstraints(fields *uploadFormFields, claims *JWTClaims) (int, string, string) {
	if claims == nil {
		return 0, "", ""
	}
	if claims.Preset != "" {
		if fields.hasDynamicFields() {
			return http.StatusForbidden, "FORBIDDEN", "Signed token restricts request to a predefined preset"
		}
		if fields.preset == "" {
			fields.preset = claims.Preset
		} else if fields.preset != claims.Preset {
			return http.StatusForbidden, "FORBIDDEN", "Requested preset does not match signed token restriction"
		}
	}
	if claims.PathPrefix != "" {
		if !config.ValidatePathPrefix(claims.PathPrefix) {
			return http.StatusForbidden, "FORBIDDEN", "Signed token contains invalid path_prefix"
		}
		if fields.pathPrefix == "" {
			fields.pathPrefix = claims.PathPrefix
		} else if fields.pathPrefix != claims.PathPrefix {
			return http.StatusForbidden, "FORBIDDEN", "Requested path_prefix does not match signed token restriction"
		}
	}
	return 0, "", ""
}

func acceptsRawImage(acceptHeader string) bool {
	if strings.TrimSpace(acceptHeader) == "" {
		return false
	}
	for _, part := range strings.Split(acceptHeader, ",") {
		mediaType, _, _ := strings.Cut(part, ";")
		mediaType = strings.ToLower(strings.TrimSpace(mediaType))
		if strings.HasPrefix(mediaType, "image/") {
			return true
		}
	}
	return false
}

func (s *Server) resolvePresetConfig(f uploadFormFields) (string, domain.PresetConfig, int, string, string) {
	if f.preset != "" {
		if f.hasDynamicFields() {
			return f.preset, domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Cannot combine preset with dynamic variant parameters"
		}
		preset, ok := s.cfg.Presets[f.preset]
		if !ok {
			return f.preset, domain.PresetConfig{}, http.StatusNotFound, "PRESET_NOT_FOUND", "Preset not found"
		}
		return f.preset, preset, 0, "", ""
	}

	if !s.cfg.AllowDynamicVariants {
		return "", domain.PresetConfig{}, http.StatusForbidden, "DYNAMIC_VARIANTS_DISABLED", "Dynamic variant parameters are disabled; specify a configured preset"
	}

	keepOriginal, err := parseOptionalBool(f.keepOriginal)
	if err != nil {
		return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Invalid keep_original value; expected true or false"
	}

	if f.variantsJSON != "" {
		if f.hasSingleVariantFields() {
			return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Cannot combine variants JSON with single-variant fields"
		}
		var variants []domain.VariantSpec
		if err := json.Unmarshal([]byte(f.variantsJSON), &variants); err != nil {
			return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Invalid variants JSON"
		}
		if err := config.ValidateDynamicVariants(variants); err != nil {
			return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", err.Error()
		}
		return "custom", domain.PresetConfig{KeepOriginal: keepOriginal, Variants: variants}, 0, "", ""
	}

	if f.format != "" {
		spec, err := buildSingleVariant(f)
		if err != nil {
			return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", err.Error()
		}
		if err := config.ValidateDynamicVariants([]domain.VariantSpec{spec}); err != nil {
			return "custom", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", err.Error()
		}
		return "custom", domain.PresetConfig{KeepOriginal: keepOriginal, Variants: []domain.VariantSpec{spec}}, 0, "", ""
	}

	if keepOriginal {
		return "custom", domain.PresetConfig{KeepOriginal: true}, 0, "", ""
	}

	return "", domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Provide preset, variants, format, or keep_original=true"
}

func buildSingleVariant(f uploadFormFields) (domain.VariantSpec, error) {
	name := f.name
	if name == "" {
		name = "image"
	}
	w, err := parseOptionalInt(f.width, "width")
	if err != nil {
		return domain.VariantSpec{}, err
	}
	h, err := parseOptionalInt(f.height, "height")
	if err != nil {
		return domain.VariantSpec{}, err
	}
	q, err := parseOptionalInt(f.quality, "quality")
	if err != nil {
		return domain.VariantSpec{}, err
	}

	var effortPtr *int
	if f.effort != "" {
		e, err := strconv.Atoi(f.effort)
		if err != nil {
			return domain.VariantSpec{}, fmt.Errorf("invalid effort value; expected integer")
		}
		effortPtr = &e
	}

	var stripPtr *bool
	if f.stripMetadata != "" {
		strip, err := strconv.ParseBool(f.stripMetadata)
		if err != nil {
			return domain.VariantSpec{}, fmt.Errorf("invalid strip_metadata value; expected true or false")
		}
		stripPtr = &strip
	}

	return domain.VariantSpec{
		Name:          name,
		Width:         w,
		Height:        h,
		Fit:           f.fit,
		Gravity:       f.gravity,
		Format:        f.format,
		Quality:       q,
		Effort:        effortPtr,
		StripMetadata: stripPtr,
	}, nil
}

func parseOptionalInt(raw, field string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s value; expected integer", field)
	}
	return n, nil
}

func parseOptionalBool(raw string) (bool, error) {
	if raw == "" {
		return false, nil
	}
	return strconv.ParseBool(raw)
}

func parseMultipartUpload(r *http.Request) (uploadFormFields, []byte, int, string, string) {
	mr, err := r.MultipartReader()
	if err != nil {
		return uploadFormFields{}, nil, http.StatusBadRequest, "BAD_REQUEST", "Request must be multipart/form-data"
	}

	var (
		fields    uploadFormFields
		fileBytes []byte
	)

	fieldTargets := map[string]*string{
		"preset":         &fields.preset,
		"asset_id":       &fields.assetID,
		"path_prefix":    &fields.pathPrefix,
		"keep_original":  &fields.keepOriginal,
		"format":         &fields.format,
		"width":          &fields.width,
		"height":         &fields.height,
		"fit":            &fields.fit,
		"gravity":        &fields.gravity,
		"quality":        &fields.quality,
		"effort":         &fields.effort,
		"strip_metadata": &fields.stripMetadata,
		"name":           &fields.name,
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return fields, nil, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit"
			}
			return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Malformed multipart body"
		}

		partName := part.FormName()
		if dst, ok := fieldTargets[partName]; ok {
			val, ok := readLimitedField(part, maxFormFieldBytes)
			_ = part.Close()
			if !ok {
				return fields, nil, http.StatusBadRequest, "BAD_REQUEST", fmt.Sprintf("Invalid %s field", partName)
			}
			*dst = strings.TrimSpace(val)
			continue
		}

		switch partName {
		case "variants":
			val, ok := readLimitedField(part, maxVariantsFieldBytes)
			_ = part.Close()
			if !ok {
				return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid variants field"
			}
			fields.variantsJSON = strings.TrimSpace(val)
		case "file":
			data, err := io.ReadAll(part)
			_ = part.Close()
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					return fields, nil, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Upload exceeds 20 MB limit"
				}
				return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Failed to read uploaded file"
			}
			fileBytes = data
		default:
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
		}
	}

	if len(fileBytes) == 0 {
		return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Missing required field: file"
	}

	if fields.assetID == "" {
		fields.assetID = newUUIDv7()
	} else if !assetIDRe.MatchString(fields.assetID) {
		return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid asset_id format"
	}

	if fields.pathPrefix != "" && !config.ValidatePathPrefix(fields.pathPrefix) {
		return fields, nil, http.StatusBadRequest, "BAD_REQUEST", "Invalid path_prefix format"
	}

	return fields, fileBytes, 0, "", ""
}

func readLimitedField(r io.Reader, limit int64) (string, bool) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(b)) > limit {
		return "", false
	}
	return string(b), true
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
