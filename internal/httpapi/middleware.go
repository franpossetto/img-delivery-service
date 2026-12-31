package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

const (
	maxRateLimiters = 10_000
	limiterTTL      = 15 * time.Minute
)

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

type limiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type authContext struct {
	clientKey string
	claims    *JWTClaims
}

type requestLog struct {
	requestID string
	preset    string
	status    int
	processMS int64
	uploadMS  int64
	totalMS   int64
	bytesIn   int
	variants  int
	errorCode string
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

func matchAPIKey(provided string, keys []string) (int, bool) {
	providedHash := sha256.Sum256([]byte(provided))
	matchedIdx := -1
	for i, k := range keys {
		keyHash := sha256.Sum256([]byte(k))
		if subtle.ConstantTimeCompare(providedHash[:], keyHash[:]) == 1 && matchedIdx == -1 {
			matchedIdx = i
		}
	}
	return matchedIdx, matchedIdx >= 0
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

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if ip := strings.TrimSpace(first); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, reqID string) (authContext, bool) {
	ac := authContext{
		clientKey: "ip:" + clientIP(r),
	}

	switch s.cfg.Auth.Mode {
	case domain.AuthModeFrontend:
		if s.cfg.Auth.Frontend.RequireSignedToken {
			token, ok := extractBearerToken(r.Header.Get("Authorization"))
			if !ok {
				s.logRequest(r, requestLog{
					requestID: reqID,
					status:    http.StatusUnauthorized,
					errorCode: "UNAUTHORIZED",
				})
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing Bearer JWT token", reqID)
				return authContext{}, false
			}

			claims, err := VerifyHS256JWT(
				token,
				s.cfg.Auth.Frontend.SigningSecret,
				s.cfg.Auth.Frontend.Issuer,
				s.now(),
			)
			if err != nil {
				msg := "Invalid Bearer JWT token"
				if err == errExpiredToken {
					msg = "Bearer JWT token has expired"
				} else if err == errInvalidIssuer {
					msg = "Bearer JWT issuer is not allowed"
				}
				s.logRequest(r, requestLog{
					requestID: reqID,
					status:    http.StatusUnauthorized,
					errorCode: "UNAUTHORIZED",
				})
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", msg, reqID)
				return authContext{}, false
			}

			ac.claims = &claims
			if claims.Sub != "" {
				ac.clientKey = "sub:" + claims.Sub
			}
		}
	case domain.AuthModeBackend:
		token, ok := extractBearerToken(r.Header.Get("Authorization"))
		if !ok {
			s.logRequest(r, requestLog{
				requestID: reqID,
				status:    http.StatusUnauthorized,
				errorCode: "UNAUTHORIZED",
			})
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing Bearer API key", reqID)
			return authContext{}, false
		}
		keyIdx, matched := matchAPIKey(token, s.cfg.Auth.Backend.APIKeys)
		if !matched {
			s.logRequest(r, requestLog{
				requestID: reqID,
				status:    http.StatusUnauthorized,
				errorCode: "UNAUTHORIZED",
			})
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid Bearer API key", reqID)
			return authContext{}, false
		}
		ac.clientKey = fmt.Sprintf("key:%d", keyIdx)
	}

	if !s.allowRate(ac.clientKey) {
		w.Header().Set("Retry-After", "1")
		s.logRequest(r, requestLog{
			requestID: reqID,
			status:    http.StatusTooManyRequests,
			errorCode: "RATE_LIMIT_EXCEEDED",
		})
		writeError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Rate limit exceeded; retry shortly", reqID)
		return authContext{}, false
	}

	return ac, true
}

func (s *Server) allowRate(clientKey string) bool {
	rpm := s.cfg.Auth.RateLimit.RequestsPerMinute
	if rpm <= 0 {
		return true
	}
	burst := s.cfg.Auth.RateLimit.Burst
	if burst <= 0 {
		burst = 1
	}

	now := s.now()
	wantLimit := rate.Limit(float64(rpm) / 60.0)

	s.limitersMu.Lock()
	defer s.limitersMu.Unlock()

	if len(s.limiters) >= maxRateLimiters {
		for k, entry := range s.limiters {
			if now.Sub(entry.lastSeen) > limiterTTL {
				delete(s.limiters, k)
			}
		}
		if len(s.limiters) >= maxRateLimiters {
			clear(s.limiters)
		}
	}

	entry, ok := s.limiters[clientKey]
	if !ok {
		entry = &limiterEntry{
			limiter:  rate.NewLimiter(wantLimit, burst),
			lastSeen: now,
		}
		s.limiters[clientKey] = entry
	} else {
		entry.lastSeen = now
	}

	return entry.limiter.Allow()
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

func (s *Server) logRequest(r *http.Request, entry requestLog) {
	if s.logger == nil {
		return
	}
	s.logger.Info("http request",
		"request_id", entry.requestID,
		"method", r.Method,
		"path", r.URL.Path,
		"auth_mode", s.cfg.Auth.Mode,
		"output_mode", s.cfg.Output.Mode,
		"preset", entry.preset,
		"status", entry.status,
		"error_code", entry.errorCode,
		"process_ms", entry.processMS,
		"upload_ms", entry.uploadMS,
		"total_ms", entry.totalMS,
		"bytes_in", entry.bytesIn,
		"variants", entry.variants,
	)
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
			} else {
				if r.Method == http.MethodOptions || strings.HasPrefix(r.URL.Path, "/v1/") {
					reqID := resolveRequestID(r, w)
					writeError(w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "Request origin is not allowed by CORS policy", reqID)
					return
				}
			}
			if w.Header().Get("Access-Control-Allow-Origin") != "" {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, X-Request-ID")
				w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, X-Image-Width, X-Image-Height, X-Image-Format")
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
