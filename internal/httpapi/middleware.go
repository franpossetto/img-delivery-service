package httpapi

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func writeError(w http.ResponseWriter, status int, code, message, requestID string) {
	writeJSON(w, status, errorEnvelope{
		Error: apiError{
			Code:      code,
			Message:   message,
			RequestID: requestID,
		},
	})
}

func resolveRequestID(r *http.Request, w http.ResponseWriter) string {
	reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if reqID == "" || len(reqID) > 128 || strings.ContainsAny(reqID, "\r\n\x00") {
		reqID = newUUIDv7()
	}
	w.Header().Set("X-Request-ID", reqID)
	return reqID
}

func newUUIDv7() string {
	if id, err := uuid.NewV7(); err == nil {
		return id.String()
	}
	return uuid.NewString()
}

func extractBearerToken(header string) (string, bool) {
	authz := strings.TrimSpace(header)
	if len(authz) < 8 || !strings.EqualFold(authz[:7], "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(authz[7:])
	if token == "" {
		return "", false
	}
	return token, true
}

func (s *Server) authenticate(r *http.Request) (domain.AppConfig, bool) {
	if s.cfgStore == nil {
		return domain.AppConfig{}, false
	}
	token, ok := extractBearerToken(r.Header.Get("Authorization"))
	if !ok {
		return domain.AppConfig{}, false
	}

	sum := sha256.Sum256([]byte(token))
	return s.cfgStore.ResolveAppByKeyHash(sum)
}

func (s *Server) allowRate(app domain.AppConfig) bool {
	rpm := app.RateLimit.RequestsPerMinute
	if rpm <= 0 {
		return true
	}
	burst := app.RateLimit.Burst
	if burst <= 0 {
		burst = 1
	}

	wantLimit := rate.Limit(float64(rpm) / 60.0)

	s.limitersMu.Lock()
	lim, ok := s.limiters[app.ID]
	if !ok {
		lim = rate.NewLimiter(wantLimit, burst)
		s.limiters[app.ID] = lim
	} else {
		if lim.Limit() != wantLimit {
			lim.SetLimit(wantLimit)
		}
		if lim.Burst() != burst {
			lim.SetBurst(burst)
		}
	}
	s.limitersMu.Unlock()

	return lim.Allow()
}

func (s *Server) evictLimiter(appID string) {
	s.limitersMu.Lock()
	delete(s.limiters, appID)
	s.limitersMu.Unlock()
}

func (s *Server) acquireSlot(ctx context.Context) (bool, error) {
	timer := time.NewTimer(s.maxQueueWait)
	defer timer.Stop()

	select {
	case s.sem <- struct{}{}:
		return true, nil
	case <-timer.C:
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (s *Server) releaseSlot() {
	<-s.sem
}

func withCORS(allowedOrigins []string, next http.Handler) http.Handler {
	if len(allowedOrigins) == 0 {
		return next
	}

	wildcard := false
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o == "*" {
			wildcard = true
			break
		}
		allowed[o] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if wildcard {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if _, ok := allowed[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
			if w.Header().Get("Access-Control-Allow-Origin") != "" {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID")
				w.Header().Set("Access-Control-Max-Age", "86400")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
