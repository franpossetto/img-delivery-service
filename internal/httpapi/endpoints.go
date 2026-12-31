package httpapi

import (
	"net/http"

	"github.com/franpossetto/img-delivery-service/internal/domain"
)

type listPresetsResponse struct {
	RequestID            string                         `json:"request_id"`
	OutputMode           string                         `json:"output_mode"`
	AllowDynamicVariants bool                           `json:"allow_dynamic_variants"`
	Presets              map[string]domain.PresetConfig `json:"presets"`
}

func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	reqID := resolveRequestID(r, w)
	if _, ok := s.authenticate(w, r, reqID); !ok {
		return
	}

	presets := s.cfg.Presets
	if presets == nil {
		presets = map[string]domain.PresetConfig{}
	}

	s.logRequest(r, requestLog{
		requestID: reqID,
		status:    http.StatusOK,
		variants:  len(presets),
	})
	writeJSON(w, http.StatusOK, listPresetsResponse{
		RequestID:            reqID,
		OutputMode:           s.cfg.Output.Mode,
		AllowDynamicVariants: s.cfg.AllowDynamicVariants,
		Presets:              presets,
	})
}
