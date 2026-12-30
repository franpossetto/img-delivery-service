package httpapi

import (
	"net/http"
	"strings"
	"time"
)

const maxStoredMetrics = 100

// RequestMetric captures bounded in-memory telemetry for recent image API requests.
type RequestMetric struct {
	RequestID      string            `json:"request_id"`
	AppID          string            `json:"app_id,omitempty"`
	Method         string            `json:"method,omitempty"`
	Endpoint       string            `json:"endpoint,omitempty"`
	Query          string            `json:"query,omitempty"`
	Preset         string            `json:"preset,omitempty"`
	AssetID        string            `json:"asset_id,omitempty"`
	PathPrefix     string            `json:"path_prefix,omitempty"`
	Status         int               `json:"status"`
	ErrorCode      string            `json:"error_code,omitempty"`
	ErrorMessage   string            `json:"error_message,omitempty"`
	ProcessMS      int64             `json:"process_ms"`
	UploadMS       int64             `json:"upload_ms"`
	TotalMS        int64             `json:"total_ms"`
	BytesIn        int               `json:"bytes_in"`
	BytesOut       int               `json:"bytes_out"`
	Variants       int               `json:"variants"`
	ContentType    string            `json:"content_type,omitempty"`
	UserAgent      string            `json:"user_agent,omitempty"`
	RemoteAddr     string            `json:"remote_addr,omitempty"`
	RequestHeaders map[string]string `json:"request_headers,omitempty"`
	Timestamp      time.Time         `json:"timestamp"`
}

var safeMetricHeaders = []string{
	"Content-Type",
	"Content-Length",
	"User-Agent",
	"Accept",
	"Origin",
	"Referer",
	"X-Request-Id",
	"X-Forwarded-For",
}

func sanitizeRequestHeaders(r *http.Request) map[string]string {
	if r == nil {
		return nil
	}
	headers := make(map[string]string)
	for _, key := range safeMetricHeaders {
		if val := strings.TrimSpace(r.Header.Get(key)); val != "" {
			headers[key] = val
		}
	}
	if r.Header.Get("Authorization") != "" {
		headers["Authorization"] = "Bearer [REDACTED]"
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}

func (s *Server) logHTTPRequest(r *http.Request, m RequestMetric) {
	if r != nil {
		if m.Method == "" {
			m.Method = r.Method
		}
		if m.Endpoint == "" {
			m.Endpoint = r.URL.Path
		}
		if m.Query == "" {
			m.Query = r.URL.RawQuery
		}
		if m.ContentType == "" {
			m.ContentType = r.Header.Get("Content-Type")
		}
		if m.UserAgent == "" {
			m.UserAgent = r.UserAgent()
		}
		if m.RemoteAddr == "" {
			m.RemoteAddr = r.RemoteAddr
		}
		if m.RequestHeaders == nil {
			m.RequestHeaders = sanitizeRequestHeaders(r)
		}
	}
	s.recordMetric(m)
	if s.logger != nil {
		s.logger.Info("http request",
			"request_id", m.RequestID,
			"app_id", m.AppID,
			"method", m.Method,
			"endpoint", m.Endpoint,
			"preset", m.Preset,
			"status", m.Status,
			"process_ms", m.ProcessMS,
			"upload_ms", m.UploadMS,
			"total_ms", m.TotalMS,
			"bytes_in", m.BytesIn,
			"variants", m.Variants,
		)
	}
}

func (s *Server) recordMetric(m RequestMetric) {
	m.Timestamp = time.Now().UTC()
	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()
	if len(s.metrics) >= maxStoredMetrics {
		copy(s.metrics, s.metrics[1:])
		s.metrics[len(s.metrics)-1] = m
		return
	}
	s.metrics = append(s.metrics, m)
}

func (s *Server) handleAdminListMetrics(w http.ResponseWriter, r *http.Request, reqID string) {
	appFilter := strings.TrimSpace(r.URL.Query().Get("app_id"))

	s.metricsMu.Lock()
	out := make([]RequestMetric, 0, len(s.metrics))
	for i := len(s.metrics) - 1; i >= 0; i-- {
		m := s.metrics[i]
		if appFilter != "" && m.AppID != appFilter {
			continue
		}
		out = append(out, m)
	}
	s.metricsMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"request_id": reqID,
		"metrics":    out,
	})
}
