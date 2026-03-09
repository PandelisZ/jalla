package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/pandelisz/jalla/internal/auth"
	"github.com/pandelisz/jalla/internal/config"
	"github.com/pandelisz/jalla/internal/providers/anthropic"
	"github.com/pandelisz/jalla/internal/providers/chatcompat"
	"github.com/pandelisz/jalla/internal/providers/gemini"
	"github.com/pandelisz/jalla/internal/providers/openai"
	"github.com/pandelisz/jalla/internal/providers/router"
	"github.com/pandelisz/jalla/internal/server"
	"github.com/pandelisz/jalla/internal/store"
)

func main() {
	var configPath string
	flag.StringVar(&configPath, "config", "", "Path to configuration file (TOML format)")
	flag.Parse()

	// Load configuration
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// Initialize structured logger
	logLevel := getLogLevel()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	}))
	slog.SetDefault(logger)

	logger.Info("Configuration loaded",
		slog.String("bind_addr", cfg.Server.BindAddr),
		slog.String("store_backend", cfg.Store.Backend),
		slog.Bool("require_auth", cfg.Server.RequireAuth),
	)

	// Create router
	r := chi.NewRouter()

	// Core middleware stack
	r.Use(middleware.RequestID)
	r.Use(server.RequestIDHeaderMiddleware)
	r.Use(middleware.RealIP)
	r.Use(server.LoggingMiddleware(logger))
	r.Use(server.RecoveryMiddleware(logger))
	r.Use(server.CORSMiddleware)

	// Initialize Firebase auth if project ID is provided
	var firebaseAuth *auth.FirebaseAuth
	firebaseProjectID := os.Getenv("FIREBASE_PROJECT_ID")
	if firebaseProjectID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		firebaseAuth, err = auth.NewFirebaseAuth(ctx, firebaseProjectID)
		cancel()
		if err != nil {
			logger.Error("Failed to initialize Firebase auth", slog.Any("error", err))
			os.Exit(1)
		}
		logger.Info("Firebase auth initialized", slog.String("project_id", firebaseProjectID))
	} else if cfg.Server.RequireAuth {
		logger.Error("FIREBASE_PROJECT_ID is required when require_auth is true")
		os.Exit(1)
	}

	// Add auth middleware (will pass through if auth not configured)
	if firebaseAuth != nil {
		r.Use(auth.AuthMiddleware(firebaseAuth, cfg, logger))
		logger.Info("Authentication middleware enabled")
	} else {
		logger.Warn("Authentication disabled - no Firebase project ID provided")
	}

	// Initialize store based on configuration
	storeConfig := store.StoreConfig{
		Backend:   cfg.Store.Backend,
		URL:       cfg.Store.URL,
		KeyPrefix: cfg.Store.KeyPrefix,
	}
	if cfg.Store.TTL > 0 {
		storeConfig.TTL = cfg.StoreTTL()
	}

	respStore, err := store.NewStore(storeConfig)
	if err != nil {
		logger.Error("Failed to initialize store", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("Store initialized", slog.String("backend", cfg.Store.Backend))

	// Initialize providers and create provider router
	routerConfig := router.RouterConfig{
		ProviderConfigs: make(map[string]router.ProviderConfig),
		ModelRouting:    make(map[string]router.ModelConfig),
	}

	// Populate model routing from configuration
	for _, model := range cfg.Models {
		if model.Alias != "" {
			routerConfig.ModelRouting[model.Alias] = router.ModelConfig{
				Alias:       model.Alias,
				TargetModel: model.Name,
				Provider:    model.Provider,
				Defaults:    nil,
			}
			logger.Info("Registered model alias",
				slog.String("alias", model.Alias),
				slog.String("target_model", model.Name),
				slog.String("provider", model.Provider),
			)
		}
	}

	// Populate provider configs from configuration
	if cfg.Providers.OpenAI.Enabled {
		routerConfig.ProviderConfigs["openai"] = router.ProviderConfig{
			Name:    "openai",
			Enabled: true,
		}
	}
	if cfg.Providers.Anthropic.Enabled {
		routerConfig.ProviderConfigs["anthropic"] = router.ProviderConfig{
			Name:    "anthropic",
			Enabled: true,
		}
	}
	if cfg.Providers.Google.Enabled {
		routerConfig.ProviderConfigs["gemini"] = router.ProviderConfig{
			Name:    "gemini",
			Enabled: true,
		}
	}

	providerRouter, err := router.NewRouter(routerConfig, logger)
	if err != nil {
		logger.Error("Failed to create provider router", slog.Any("error", err))
		os.Exit(1)
	}

	var registeredProviders []string

	// Initialize OpenAI provider if enabled and API key is available
	if cfg.Providers.OpenAI.Enabled {
		openaiKey := os.Getenv("OPENAI_API_KEY")
		if cfg.Providers.OpenAI.APIKeyEnv != "" {
			openaiKey = os.Getenv(cfg.Providers.OpenAI.APIKeyEnv)
		}
		if openaiKey != "" {
			opts := []openai.Option{}
			if cfg.Providers.OpenAI.BaseURL != "" {
				opts = append(opts, openai.WithBaseURL(cfg.Providers.OpenAI.BaseURL))
			}
			openaiProvider := openai.NewOpenAIProvider(openaiKey, opts...)
			if err := providerRouter.Register(openaiProvider); err != nil {
				logger.Error("Failed to register OpenAI provider", slog.Any("error", err))
			} else {
				registeredProviders = append(registeredProviders, "openai")
			}
		} else {
			logger.Warn("OpenAI provider enabled but no API key found")
		}
	}

	// Initialize Anthropic provider if enabled and API key is available
	if cfg.Providers.Anthropic.Enabled {
		anthropicKey := os.Getenv("ANTHROPIC_API_KEY")
		if cfg.Providers.Anthropic.APIKeyEnv != "" {
			anthropicKey = os.Getenv(cfg.Providers.Anthropic.APIKeyEnv)
		}
		if anthropicKey != "" {
			opts := []anthropic.Option{}
			if cfg.Providers.Anthropic.BaseURL != "" {
				opts = append(opts, anthropic.WithBaseURL(cfg.Providers.Anthropic.BaseURL))
			}
			anthropicProvider := anthropic.NewAnthropicProvider(anthropicKey, opts...)
			if err := providerRouter.Register(anthropicProvider); err != nil {
				logger.Error("Failed to register Anthropic provider", slog.Any("error", err))
			} else {
				registeredProviders = append(registeredProviders, "anthropic")
			}
		} else {
			logger.Warn("Anthropic provider enabled but no API key found")
		}
	}

	// Initialize Gemini provider if enabled and API key is available
	if cfg.Providers.Google.Enabled {
		geminiKey := os.Getenv("GEMINI_API_KEY")
		if cfg.Providers.Google.APIKeyEnv != "" {
			geminiKey = os.Getenv(cfg.Providers.Google.APIKeyEnv)
		}
		if geminiKey != "" {
			opts := []gemini.Option{}
			if cfg.Providers.Google.BaseURL != "" {
				opts = append(opts, gemini.WithBaseURL(cfg.Providers.Google.BaseURL))
			}
			geminiProvider := gemini.NewGeminiProvider(geminiKey, opts...)
			if err := providerRouter.Register(geminiProvider); err != nil {
				logger.Error("Failed to register Gemini provider", slog.Any("error", err))
			} else {
				registeredProviders = append(registeredProviders, "gemini")
			}
		} else {
			logger.Warn("Gemini provider enabled but no API key found")
		}
	}

	// Initialize ChatCompat provider for legacy OpenAI models
	// Can use OpenAI's key since it's for legacy OpenAI models
	openaiKey := os.Getenv("OPENAI_API_KEY")
	if cfg.Providers.OpenAI.APIKeyEnv != "" {
		openaiKey = os.Getenv(cfg.Providers.OpenAI.APIKeyEnv)
	}
	if openaiKey != "" {
		chatCompatProvider := chatcompat.NewChatCompatProvider(openaiKey)
		if err := providerRouter.Register(chatCompatProvider); err != nil {
			logger.Error("Failed to register ChatCompat provider", slog.Any("error", err))
		} else {
			registeredProviders = append(registeredProviders, "chatcompat")
		}
	}

	logger.Info("Providers initialized", slog.Any("registered", registeredProviders))

	// Health and metrics endpoints (bypass auth)
	r.Get("/health", server.HealthHandler(cfg, logger))
	r.Get("/healthz", server.SimpleHealthzHandler(logger))
	r.Get("/metrics", func(w http.ResponseWriter, r *http.Request) {
		// TODO: Implement Prometheus metrics endpoint
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("# Metrics endpoint placeholder\n"))
	})

	// API routes
	r.Route("/responses", func(r chi.Router) {
		r.Post("/", server.CreateResponseHandler(providerRouter, respStore))
		r.Get("/", server.ResponsesWebsocketHandler())
	})

	// Versioned API routes
	r.Route("/v1/responses", func(r chi.Router) {
		r.Post("/", server.CreateResponseHandler(providerRouter, respStore))
		r.Get("/", server.ResponsesWebsocketHandler())
	})

	// Determine server port
	port := cfg.Server.BindAddr
	if port == "" || port == ":8080" {
		// Check environment variables for port
		if envPort := os.Getenv("JALLA_PORT"); envPort != "" {
			port = ":" + envPort
		} else if envPort := os.Getenv("PORT"); envPort != "" {
			port = ":" + envPort
		} else {
			port = ":8787" // Default port
		}
	}

	// Create HTTP server
	srv := &http.Server{
		Addr:         port,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Start server in a goroutine
	go func() {
		logger.Info("Starting server", slog.String("addr", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Server failed", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown", slog.Any("error", err))
	}

	logger.Info("Server stopped")
}

// getLogLevel returns the slog level based on JALLA_LOG_LEVEL environment variable.
func getLogLevel() slog.Level {
	level := os.Getenv("JALLA_LOG_LEVEL")
	switch level {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
