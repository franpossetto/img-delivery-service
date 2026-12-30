package httpapi

import (
	"context"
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

var (
	assetIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	segmentRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

type uploadResponse struct {
	RequestID  string                     `json:"request_id"`
	AppID      string                     `json:"app_id"`
	Preset     string                     `json:"preset,omitempty"`
	AssetID    string                     `json:"asset_id"`
	DurationMS int64                      `json:"duration_ms"`
	Variants   []pipeline.UploadedVariant `json:"variants"`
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

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)

	prepared, release, ok := s.prepareImageRequest(w, r, reqID)
	if !ok {
		return
	}
	defer release()

	procCtx, cancel := context.WithTimeout(r.Context(), defaultProcessingTimeout)
	defer cancel()

	res, err := s.pipeline.Process(procCtx, pipeline.ProcessInput{
		App:        prepared.app,
		Preset:     prepared.preset,
		AssetID:    prepared.assetID,
		PathPrefix: prepared.pathPrefix,
		Data:       prepared.fileBytes,
	})
	if err != nil {
		errStatus, errCode, errMsg := mapPipelineError(err)
		s.logHTTPRequest(r, RequestMetric{
			RequestID:    reqID,
			AppID:        prepared.app.ID,
			Preset:       prepared.presetLabel,
			AssetID:      prepared.assetID,
			PathPrefix:   prepared.pathPrefix,
			Status:       errStatus,
			ErrorCode:    errCode,
			ErrorMessage: errMsg,
			BytesIn:      len(prepared.fileBytes),
		})
		writeError(w, errStatus, errCode, errMsg, reqID)
		return
	}

	var bytesOut int
	for _, v := range res.Variants {
		bytesOut += v.SizeBytes
	}
	s.logHTTPRequest(r, RequestMetric{
		RequestID:  reqID,
		AppID:      prepared.app.ID,
		Preset:     prepared.presetLabel,
		AssetID:    prepared.assetID,
		PathPrefix: prepared.pathPrefix,
		Status:     http.StatusOK,
		ProcessMS:  res.ProcessMS,
		UploadMS:   res.UploadMS,
		TotalMS:    res.DurationMS,
		BytesIn:    len(prepared.fileBytes),
		BytesOut:   bytesOut,
		Variants:   len(res.Variants),
	})
	writeJSON(w, http.StatusOK, uploadResponse{
		RequestID:  reqID,
		AppID:      prepared.app.ID,
		Preset:     prepared.presetLabel,
		AssetID:    prepared.assetID,
		DurationMS: res.DurationMS,
		Variants:   res.Variants,
	})
}

func (s *Server) resolvePresetConfig(appID string, f uploadFormFields) (string, domain.PresetConfig, int, string, string) {
	if f.preset != "" {
		if f.variantsJSON != "" || f.keepOriginal != "" || f.hasSingleVariantFields() {
			return f.preset, domain.PresetConfig{}, http.StatusBadRequest, "BAD_REQUEST", "Cannot combine preset with dynamic variant parameters"
		}
		preset, ok := s.cfgStore.GetPreset(appID, f.preset)
		if !ok {
			return f.preset, domain.PresetConfig{}, http.StatusNotFound, "PRESET_NOT_FOUND", "Preset not found for application"
		}
		return f.preset, preset, 0, "", ""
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

	if fields.pathPrefix != "" && !isValidPathPrefix(fields.pathPrefix) {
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
