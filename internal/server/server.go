package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/pandelisz/jalla/internal/config"
	"github.com/pandelisz/jalla/internal/providers/router"
	"github.com/pandelisz/jalla/internal/store"
)

// Server holds the HTTP server configuration, router, and logger.
type Server struct {
	Config   *config.Config
	Router   *chi.Mux
	Logger   *slog.Logger
	server   *http.Server
	addr     string
	draining bool
	providerRouter *router.Router
	respStore      store.Store
}

// NewServer creates a new HTTP server with the given configuration.
func NewServer(cfg *config.Config, logger *slog.Logger, providerRouter *router.Router, respStore store.Store) (*Server, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}

	if logger == nil {
		logger = slog.Default()
	}

	s := &Server{
		Config:         cfg,
		Logger:         logger,
		Router:         chi.NewRouter(),
		providerRouter: providerRouter,
		respStore:      respStore,
	}

	// Set package-level reference for health checks
	serverInstance = s

	s.setupRoutes()

	return s, nil
}

// setupRoutes configures all routes for the server.
func (s *Server) setupRoutes() {
	// Core middleware stack
	s.Router.Use(middleware.RequestID)
	s.Router.Use(RequestIDHeaderMiddleware)
	s.Router.Use(LoggingMiddleware(s.Logger))
	s.Router.Use(RecoveryMiddleware(s.Logger))
	s.Router.Use(CORSMiddleware)

	// Health and metrics endpoints (no auth required)
	s.Router.Get("/health", HealthHandler(s.Config, s.Logger))
	s.Router.Get("/healthz", SimpleHealthzHandler(s.Logger))
	s.Router.Get("/metrics", metricsHandler)

	// Drain endpoint (for graceful shutdown)
	s.Router.Post("/drain", s.drainHandler)

	// API routes
	s.Router.Route("/responses", func(r chi.Router) {
		r.Post("/", CreateResponseHandler(s.providerRouter, s.respStore))
		r.Get("/", ResponsesWebsocketHandler())
	})

	// Versioned API routes
	s.Router.Route("/v1/responses", func(r chi.Router) {
		r.Post("/", CreateResponseHandler(s.providerRouter, s.respStore))
		r.Get("/", ResponsesWebsocketHandler())
	})
}

// Start begins listening for HTTP requests on the specified address.
func (s *Server) Start(addr string) error {
	s.addr = addr
	s.server = &http.Server{
		Addr:         addr,
		Handler:      s.Router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	s.Logger.Info("starting HTTP server",
		"addr", addr,
	)

	if err := s.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server failed: %w", err)
	}

	return nil
}

// Shutdown gracefully shuts down the server with the given timeout.
func (s *Server) Shutdown(ctx context.Context) error {
	s.Logger.Info("shutting down HTTP server")

	if s.server == nil {
		return nil
	}

	// Set draining state
	s.draining = true

	return s.server.Shutdown(ctx)
}

// IsDraining returns whether the server is in draining state.
func (s *Server) IsDraining() bool {
	return s.draining
}
