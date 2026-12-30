package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
	"golang.org/x/time/rate"
)

const (
	defaultMaxConcurrentJobs = 3
	defaultMaxQueueWait      = 5 * time.Second
	defaultProcessingTimeout = 30 * time.Second
)

// Dependencies groups the collaborators required by the HTTP router.
type Dependencies struct {
	Processor         domain.ImageProcessor
	ConfigStore       domain.ConfigStore
	Pipeline          *pipeline.Service
	Logger            *slog.Logger
	MaxConcurrentJobs int
	MaxQueueWait      time.Duration
	AllowedOrigins    []string
	AdminToken        string
	StudioEnabled     bool
}

// Server handles HTTP requests for health probes and image uploads.
type Server struct {
	proc         domain.ImageProcessor
	cfgStore     domain.ConfigStore
	pipeline     *pipeline.Service
	logger       *slog.Logger
	sem          chan struct{}
	maxQueueWait time.Duration
	adminToken   string

	limitersMu sync.Mutex
	limiters   map[string]*rate.Limiter

	metricsMu sync.Mutex
	metrics   []RequestMetric
}

// NewRouter builds the net/http handler for all V1 routes.
func NewRouter(deps Dependencies) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxJobs := deps.MaxConcurrentJobs
	if maxJobs <= 0 {
		maxJobs = defaultMaxConcurrentJobs
	}
	queueWait := deps.MaxQueueWait
	if queueWait <= 0 {
		queueWait = defaultMaxQueueWait
	}

	s := &Server{
		proc:         deps.Processor,
		cfgStore:     deps.ConfigStore,
		pipeline:     deps.Pipeline,
		logger:       logger,
		sem:          make(chan struct{}, maxJobs),
		maxQueueWait: queueWait,
		adminToken:   deps.AdminToken,
		limiters:     make(map[string]*rate.Limiter),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /v1/presets", s.handleListPresets)
	mux.HandleFunc("POST /v1/images", s.handleUpload)
	mux.HandleFunc("POST /v1/images/preview", s.handlePreview)
	mux.HandleFunc("DELETE /v1/images/{asset_id}", s.handleDeleteAsset)
	s.registerAdminRoutes(mux)
	if deps.StudioEnabled {
		s.registerStudioRoutes(mux)
	}
	return withCORS(deps.AllowedOrigins, mux)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.proc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "not_ready",
			"reason": "vips_unavailable",
		})
		return
	}
	if err := s.proc.Ready(r.Context()); err != nil {
		s.logger.Warn("readiness check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "not_ready",
			"reason": "vips_unavailable",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
