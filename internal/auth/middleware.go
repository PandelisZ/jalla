package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/pandelisz/jalla/internal/config"
)

// contextKey is a type for context keys to avoid collisions.
type contextKey string

const (
	// ContextKeyUID is the key for storing the user ID in the request context.
	ContextKeyUID contextKey = "jalla_uid"
)

// AuthMiddleware creates an HTTP middleware that verifies Firebase authentication.
// It extracts the Bearer token from the Authorization header, verifies it with Firebase,
// and adds the user ID to the request context and headers.
// Health endpoints (/health, /healthz, /metrics) bypass authentication.
// If requireAuth is false, the middleware will still extract and verify tokens when present
// but will not reject requests without them.
func AuthMiddleware(auth *FirebaseAuth, cfg *config.Config, logger *slog.Logger) func(http.Handler) http.Handler {
	requireAuth := cfg.Server.RequireAuth

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip auth for health and metrics endpoints
			if isHealthEndpoint(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			requestID := r.Header.Get("X-Request-ID")
			path := r.URL.Path
			method := r.Method

			// Extract Bearer token from Authorization header
			authHeader := r.Header.Get("Authorization")
			var token string
			if strings.HasPrefix(authHeader, "Bearer ") {
				token = strings.TrimPrefix(authHeader, "Bearer ")
			}

			// If no auth header and auth is not required, pass through
			if token == "" && !requireAuth {
				logger.Debug("request without auth token allowed (auth not required)",
					"request_id", requestID,
					"path", path,
					"method", method,
				)
				next.ServeHTTP(w, r)
				return
			}

			// If no token and auth is required, reject
			if token == "" && requireAuth {
				logger.Warn("request without auth token rejected",
					"request_id", requestID,
					"path", path,
					"method", method,
				)
				writeAuthError(w, "missing authorization token")
				return
			}

			// Verify the token with Firebase
			ctx := r.Context()
			decodedToken, err := auth.VerifyToken(ctx, token)
			if err != nil {
				logger.Warn("token verification failed",
					"request_id", requestID,
					"path", path,
					"method", method,
					"error", err.Error(),
				)
				writeAuthError(w, "invalid authorization token")
				return
			}

			uid := decodedToken.UID

			// Log successful authentication
			logger.Info("request authenticated",
				"request_id", requestID,
				"path", path,
				"method", method,
				"uid", uid,
			)

			// Add UID to request context
			ctx = context.WithValue(ctx, ContextKeyUID, uid)
			r = r.WithContext(ctx)

			// Add UID to request headers for downstream handlers
			r.Header.Set("X-Jalla-UID", uid)

			next.ServeHTTP(w, r)
		})
	}
}

// isHealthEndpoint returns true if the path is a health or metrics endpoint.
func isHealthEndpoint(path string) bool {
	switch path {
	case "/health", "/healthz", "/metrics":
		return true
	default:
		return false
	}
}

// writeAuthError writes a JSON error response for authentication failures.
func writeAuthError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]interface{}{
			"code":    "unauthorized",
			"message": message,
		},
	})
}

// GetUIDFromContext retrieves the user ID from the request context.
// Returns empty string if no UID is present.
func GetUIDFromContext(ctx context.Context) string {
	if uid, ok := ctx.Value(ContextKeyUID).(string); ok {
		return uid
	}
	return ""
}
