package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
)

const (
	defaultMaxConcurrentJobs = 3
	defaultMaxQueueWait      = 5 * time.Second
	defaultProcessingTimeout = 30 * time.Second
)

// Dependencies groups the collaborators required by the HTTP router.
type Dependencies struct {
	Config    config.Config
	Processor domain.ImageProcessor
	Pipeline  *pipeline.Service
	Logger    *slog.Logger
	Now       func() time.Time
}

// Server handles HTTP requests for health probes and image processing endpoints.
type Server struct {
	cfg          config.Config
	proc         domain.ImageProcessor
	pipeline     *pipeline.Service
	logger       *slog.Logger
	sem          chan struct{}
	maxQueueWait time.Duration
	now          func() time.Time

	limitersMu sync.Mutex
	limiters   map[string]*limiterEntry
}

// NewRouter builds the stdlib net/http handler for all API routes.
func NewRouter(deps Dependencies) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxJobs := deps.Config.Runtime.MaxConcurrentJobs
	if maxJobs <= 0 {
		maxJobs = defaultMaxConcurrentJobs
	}
	queueWait := deps.Config.Runtime.MaxQueueWait
	if queueWait <= 0 {
		queueWait = defaultMaxQueueWait
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	s := &Server{
		cfg:          deps.Config,
		proc:         deps.Processor,
		pipeline:     deps.Pipeline,
		logger:       logger,
		sem:          make(chan struct{}, maxJobs),
		maxQueueWait: queueWait,
		now:          nowFn,
		limiters:     make(map[string]*limiterEntry),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /v1/presets", s.handleListPresets)
	mux.HandleFunc("POST /v1/images", s.handleProcessImage)

	if deps.Config.Auth.Mode == domain.AuthModeFrontend {
		return withCORS(deps.Config.Auth.Frontend.AllowedOrigins, mux)
	}
	return mux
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
