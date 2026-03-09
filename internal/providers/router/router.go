package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// Router routes requests to providers based on model and configuration.
// It supports model aliases, explicit provider routing, failover, and load balancing.
type Router struct {
	providers       map[string]providers.Provider
	config          RouterConfig
	loadBalancer    LoadBalancer
	healthChecker   HealthChecker
	modelCache      map[string]cacheEntry // Cache for resolved models
	modelCacheMu    sync.RWMutex
	logger          *slog.Logger
}

// cacheEntry caches model resolution results.
type cacheEntry struct {
	targetModel      string
	providerOverride string
	defaults         map[string]interface{}
}

// NewRouter creates a new provider router with the given configuration.
func NewRouter(config RouterConfig, logger *slog.Logger) (*Router, error) {
	if logger == nil {
		logger = slog.Default()
	}

	// Validate configuration
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid router config: %w", err)
	}

	// Create load balancer
	lb := NewBalancer(config.LoadBalancerConfig, config.ProviderConfigs)

	router := &Router{
		providers:    make(map[string]providers.Provider),
		config:       config,
		loadBalancer: lb,
		modelCache:   make(map[string]cacheEntry),
		logger:       logger.With("component", "router"),
	}

	return router, nil
}

// Register registers a provider with the router.
// The provider's Name() must be unique within this router.
func (r *Router) Register(provider providers.Provider) error {
	if provider == nil {
		return errors.New("cannot register nil provider")
	}

	name := provider.Name()
	if name == "" {
		return errors.New("provider has empty name")
	}

	r.logger.Info("registering provider", slog.String("name", name))

	// Check if provider is enabled in config
	if pc, ok := r.config.ProviderConfigs[name]; ok && !pc.Enabled {
		r.logger.Warn("provider is disabled in config, skipping", slog.String("name", name))
		return nil
	}

	r.providers[name] = provider
	return nil
}

// Route finds the best provider for the given model.
// It resolves model aliases and applies provider overrides from config.
func (r *Router) Route(model string) (providers.Provider, error) {
	if model == "" {
		return nil, errors.New("model cannot be empty")
	}

	// Resolve model alias
	targetModel, providerOverride, err := r.ResolveModel(model)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve model %q: %w", model, err)
	}

	r.logger.Debug("routing request",
		slog.String("original_model", model),
		slog.String("target_model", targetModel),
		slog.String("provider_override", providerOverride),
	)

	// If provider override is specified, use that provider
	if providerOverride != "" {
		provider, ok := r.providers[providerOverride]
		if !ok {
			return nil, fmt.Errorf("provider %q not found for model %q", providerOverride, model)
		}
		if !provider.Supports(targetModel) {
			return nil, fmt.Errorf("provider %q does not support model %q", providerOverride, targetModel)
		}
		return provider, nil
	}

	// Find providers that support this model
	candidates := r.findSupportingProviders(targetModel)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no provider found for model %q", model)
	}

	// Filter to healthy providers if health checker is available
	if r.healthChecker != nil {
		candidates = FilterHealthy(r.healthChecker, candidates)
		if len(candidates) == 0 {
			return nil, fmt.Errorf("no healthy provider found for model %q", model)
		}
	}

	// Use load balancer to select one
	provider := r.loadBalancer.Select(candidates)
	if provider == nil {
		return nil, fmt.Errorf("load balancer could not select provider for model %q", model)
	}

	r.logger.Debug("selected provider",
		slog.String("model", model),
		slog.String("provider", provider.Name()),
	)

	return provider, nil
}

// findSupportingProviders returns all registered providers that support the given model.
func (r *Router) findSupportingProviders(model string) []providers.Provider {
	var candidates []providers.Provider
	for _, p := range r.providers {
		if p.Supports(model) {
			candidates = append(candidates, p)
		}
	}
	return candidates
}

// CreateResponse sends a request to the appropriate provider.
// It handles model alias resolution and provider selection.
func (r *Router) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Clone request to avoid mutating the original
	reqCopy := *req

	// Resolve model alias
	targetModel, providerOverride, err := r.ResolveModel(req.Model)
	if err != nil {
		return nil, err
	}
	reqCopy.Model = targetModel

	// Apply model defaults
	if defaults := r.GetModelDefaults(req.Model); len(defaults) > 0 {
		reqCopy = r.applyDefaults(reqCopy, defaults)
	}

	// Route to provider
	var provider providers.Provider
	if providerOverride != "" {
		var ok bool
		provider, ok = r.providers[providerOverride]
		if !ok {
			return nil, fmt.Errorf("provider %q not found", providerOverride)
		}
	} else {
		provider, err = r.Route(req.Model)
		if err != nil {
			return nil, err
		}
	}

	r.logger.Info("creating response",
		slog.String("model", req.Model),
		slog.String("target_model", targetModel),
		slog.String("provider", provider.Name()),
	)

	return provider.CreateResponse(ctx, &reqCopy)
}

// CreateResponseStream sends a streaming request to the appropriate provider.
func (r *Router) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Clone request to avoid mutating the original
	reqCopy := *req

	// Resolve model alias
	targetModel, providerOverride, err := r.ResolveModel(req.Model)
	if err != nil {
		return nil, err
	}
	reqCopy.Model = targetModel

	// Apply model defaults
	if defaults := r.GetModelDefaults(req.Model); len(defaults) > 0 {
		reqCopy = r.applyDefaults(reqCopy, defaults)
	}

	// Route to provider
	var provider providers.Provider
	if providerOverride != "" {
		var ok bool
		provider, ok = r.providers[providerOverride]
		if !ok {
			return nil, fmt.Errorf("provider %q not found", providerOverride)
		}
	} else {
		provider, err = r.Route(req.Model)
		if err != nil {
			return nil, err
		}
	}

	r.logger.Info("creating response stream",
		slog.String("model", req.Model),
		slog.String("target_model", targetModel),
		slog.String("provider", provider.Name()),
	)

	return provider.CreateResponseStream(ctx, &reqCopy)
}

// ResolveModel resolves a model alias to its target model and provider override.
func (r *Router) ResolveModel(alias string) (targetModel, providerOverride string, err error) {
	r.modelCacheMu.RLock()
	if entry, ok := r.modelCache[alias]; ok {
		r.modelCacheMu.RUnlock()
		return entry.targetModel, entry.providerOverride, nil
	}
	r.modelCacheMu.RUnlock()

	// Resolve using config
	targetModel, providerOverride, err = r.config.ResolveModel(alias)
	if err != nil {
		return "", "", err
	}

	// Cache the result
	r.modelCacheMu.Lock()
	r.modelCache[alias] = cacheEntry{
		targetModel:      targetModel,
		providerOverride: providerOverride,
		defaults:         r.config.GetModelDefaults(alias),
	}
	r.modelCacheMu.Unlock()

	return targetModel, providerOverride, nil
}

// GetModelDefaults returns default parameters for a model alias.
func (r *Router) GetModelDefaults(alias string) map[string]interface{} {
	r.modelCacheMu.RLock()
	defer r.modelCacheMu.RUnlock()
	
	if entry, ok := r.modelCache[alias]; ok {
		return entry.defaults
	}
	
	return r.config.GetModelDefaults(alias)
}

// applyDefaults applies default parameters to a request.
func (r *Router) applyDefaults(req types.CreateResponseRequest, defaults map[string]interface{}) types.CreateResponseRequest {
	// Apply temperature default
	if req.Temperature == nil {
		if t, ok := defaults["temperature"].(float64); ok {
			req.Temperature = &t
		}
	}

	// Apply max_output_tokens default
	if req.MaxOutputTokens == nil {
		if m, ok := defaults["max_output_tokens"].(uint64); ok {
			req.MaxOutputTokens = &m
		}
	}

	// Apply top_p default
	if req.TopP == nil {
		if t, ok := defaults["top_p"].(float64); ok {
			req.TopP = &t
		}
	}

	return req
}

// GetProvider returns a registered provider by name.
func (r *Router) GetProvider(name string) (providers.Provider, bool) {
	p, ok := r.providers[name]
	return p, ok
}

// ListProviders returns a list of all registered provider names.
func (r *Router) ListProviders() []string {
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	return names
}

// SetHealthChecker sets the health checker for the router.
func (r *Router) SetHealthChecker(checker HealthChecker) {
	r.healthChecker = checker
}

// ClearCache clears the model resolution cache.
func (r *Router) ClearCache() {
	r.modelCacheMu.Lock()
	r.modelCache = make(map[string]cacheEntry)
	r.modelCacheMu.Unlock()
}

// GetConfig returns the router configuration.
func (r *Router) GetConfig() RouterConfig {
	return r.config
}
