package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/pandelisz/jalla/internal/config"
)

// HealthStatus represents the health status of the service.
type HealthStatus string

const (
	HealthStatusHealthy   HealthStatus = "healthy"
	HealthStatusUnhealthy HealthStatus = "unhealthy"
	HealthStatusDegraded  HealthStatus = "degraded"
)

// HealthResponse represents the response structure for health checks.
type HealthResponse struct {
	Status    HealthStatus       `json:"status"`
	Timestamp time.Time          `json:"timestamp"`
	Version   string             `json:"version,omitempty"`
	Services  map[string]ServiceHealth `json:"services,omitempty"`
}

// ServiceHealth represents the health of a specific service/dependency.
type ServiceHealth struct {
	Status  HealthStatus `json:"status"`
	Message string       `json:"message,omitempty"`
}

// HealthzResponse represents the Kubernetes-style health check response.
type HealthzResponse struct {
	Status    string    `json:"status"`
	Timestamp time.Time `json:"timestamp"`
}

// HealthHandler returns a handler for basic health checks.
func HealthHandler(cfg *config.Config, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")

		response := HealthResponse{
			Status:    HealthStatusHealthy,
			Timestamp: time.Now().UTC(),
			Version:   "0.1.0", // TODO: inject at build time
		}

		// Check if server is draining
		if serverInstance != nil && serverInstance.IsDraining() {
			response.Status = HealthStatusUnhealthy
			logger.Warn("health check: server is draining",
				"request_id", requestID,
				)
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			w.WriteHeader(http.StatusOK)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}
}

// HealthzHandler returns a handler for Kubernetes-style health checks.
// It performs deeper health checks including dependency status.
func HealthzHandler(cfg *config.Config, logger *slog.Logger, checkDependencies func() map[string]ServiceHealth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		start := time.Now()

		response := HealthResponse{
			Status:    HealthStatusHealthy,
			Timestamp: time.Now().UTC(),
			Version:   "0.1.0",
			Services:  make(map[string]ServiceHealth),
		}

		// Check if server is draining
		if serverInstance != nil && serverInstance.IsDraining() {
			response.Status = HealthStatusUnhealthy
			response.Services["server"] = ServiceHealth{
				Status:  HealthStatusUnhealthy,
				Message: "server is draining",
			}
		} else {
			response.Services["server"] = ServiceHealth{
				Status: HealthStatusHealthy,
			}
		}

		// Check store if configured
		if cfg.Store.Backend != "memory" {
			// TODO: Add actual store health check when store implementation is ready
			response.Services["store"] = ServiceHealth{
				Status: HealthStatusHealthy,
			}
		}

		// Run custom dependency checks if provided
		if checkDependencies != nil {
			deps := checkDependencies()
			for name, health := range deps {
				response.Services[name] = health
				if health.Status != HealthStatusHealthy && response.Status == HealthStatusHealthy {
					response.Status = HealthStatusDegraded
				}
			}
		}

		// Determine overall status
		for _, svc := range response.Services {
			if svc.Status == HealthStatusUnhealthy {
				response.Status = HealthStatusUnhealthy
				break
			}
		}

		duration := time.Since(start)

		// Set appropriate status code
		var statusCode int
		switch response.Status {
		case HealthStatusHealthy:
			statusCode = http.StatusOK
		case HealthStatusDegraded:
			statusCode = http.StatusOK // Kubernetes still considers this healthy
		case HealthStatusUnhealthy:
			statusCode = http.StatusServiceUnavailable
		}

		logger.Debug("healthz check completed",
			"request_id", requestID,
			"status", response.Status,
			"duration_ms", duration.Milliseconds(),
		)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		json.NewEncoder(w).Encode(response)
	}
}

// SimpleHealthzHandler returns a simple Kubernetes-style health check handler
// without deep dependency checks.
func SimpleHealthzHandler(logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")

		response := HealthzResponse{
			Status:    "ok",
			Timestamp: time.Now().UTC(),
		}

		logger.Debug("simple healthz check",
			"request_id", requestID,
		)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	}
}

// serverInstance is a package-level reference to the server for health checks.
// This is set by the server when it's created.
var serverInstance *Server
