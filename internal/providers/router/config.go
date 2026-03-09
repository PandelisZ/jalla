// Package router provides request routing, failover, and load balancing for LLM providers.
package router

import (
	"errors"
	"fmt"
)

// RouterConfig holds the configuration for the provider router.
type RouterConfig struct {
	// ProviderConfigs maps provider names to their configurations.
	ProviderConfigs map[string]ProviderConfig `json:"provider_configs"`

	// ModelRouting maps model aliases to their routing configurations.
	ModelRouting map[string]ModelConfig `json:"model_routing"`

	// FailoverRules defines failover behavior for specific models or aliases.
	FailoverRules []FailoverConfig `json:"failover_rules"`

	// LoadBalancerConfig specifies the load balancing strategy.
	LoadBalancerConfig LoadBalancerConfig `json:"load_balancer"`
}

// ProviderConfig holds configuration for a single provider.
type ProviderConfig struct {
	// Name is the provider's identifier.
	Name string `json:"name"`

	// Enabled indicates whether this provider is active.
	Enabled bool `json:"enabled"`

	// Weight is the weight for weighted load balancing (0 = equal weight).
	Weight int `json:"weight"`

	// Priority determines order when selecting providers (lower = higher priority).
	Priority int `json:"priority"`
}

// ModelConfig holds configuration for a model alias.
type ModelConfig struct {
	// Alias is the model alias (e.g., "default", "fast", "smart").
	Alias string `json:"alias"`

	// TargetModel is the actual model to use (e.g., "gpt-4.1").
	TargetModel string `json:"target_model"`

	// Provider is the explicit provider to use (empty = auto-select).
	Provider string `json:"provider,omitempty"`

	// Defaults contains default parameters for this model.
	Defaults map[string]interface{} `json:"defaults,omitempty"`
}

// FailoverConfig defines failover behavior for a model or alias.
type FailoverConfig struct {
	// Model is the model or alias this rule applies to.
	Model string `json:"model"`

	// Primary is the primary provider name.
	Primary string `json:"primary"`

	// Fallbacks are the fallback providers in order of preference.
	Fallbacks []FailoverBackendConfig `json:"fallbacks"`

	// TriggerStatuses are HTTP status codes that trigger failover.
	// Defaults to [429, 500, 502, 503, 504] if empty.
	TriggerStatuses []int `json:"trigger_statuses,omitempty"`

	// MaxAttempts is the maximum failover attempts per fallback (default 3).
	MaxAttempts int `json:"max_attempts,omitempty"`
}

// FailoverBackendConfig defines a single fallback provider.
type FailoverBackendConfig struct {
	// Provider is the fallback provider name.
	Provider string `json:"provider"`

	// TriggerOnStatus codes that trigger this specific fallback.
	// If empty, uses the parent FailoverConfig.TriggerStatuses.
	TriggerOnStatus []int `json:"trigger_on_status,omitempty"`
}

// LoadBalancerConfig holds load balancer settings.
type LoadBalancerConfig struct {
	// Strategy is the load balancing strategy: "round_robin", "random", "weighted".
	Strategy string `json:"strategy"`

	// HealthCheckInterval is the interval between health checks.
	HealthCheckInterval string `json:"health_check_interval,omitempty"`

	// HealthCheckTimeout is the timeout for health check requests.
	HealthCheckTimeout string `json:"health_check_timeout,omitempty"`
}

// Validate checks the router configuration for errors.
func (c *RouterConfig) Validate() error {
	if c == nil {
		return errors.New("router config is nil")
	}

	// Validate provider configs
	for name, pc := range c.ProviderConfigs {
		if name == "" {
			return errors.New("provider config has empty name")
		}
		if pc.Name == "" {
			return fmt.Errorf("provider %q has empty name field", name)
		}
		if pc.Weight < 0 {
			return fmt.Errorf("provider %q has negative weight", name)
		}
	}

	// Validate model routing
	for alias, mc := range c.ModelRouting {
		if alias == "" {
			return errors.New("model routing has empty alias")
		}
		if mc.Alias == "" {
			return fmt.Errorf("model config %q has empty alias field", alias)
		}
		if mc.TargetModel == "" {
			return fmt.Errorf("model config %q has empty target_model", alias)
		}
		if mc.Provider != "" {
			// Validate provider exists
			if _, ok := c.ProviderConfigs[mc.Provider]; !ok {
				return fmt.Errorf("model config %q references unknown provider %q", alias, mc.Provider)
			}
		}
	}

	// Validate failover rules
	for i, fr := range c.FailoverRules {
		if fr.Model == "" {
			return fmt.Errorf("failover rule %d has empty model", i)
		}
		if fr.Primary == "" {
			return fmt.Errorf("failover rule %d has empty primary", i)
		}
		if _, ok := c.ProviderConfigs[fr.Primary]; !ok {
			return fmt.Errorf("failover rule %d references unknown primary provider %q", i, fr.Primary)
		}
		for j, fb := range fr.Fallbacks {
			if fb.Provider == "" {
				return fmt.Errorf("failover rule %d fallback %d has empty provider", i, j)
			}
			if _, ok := c.ProviderConfigs[fb.Provider]; !ok {
				return fmt.Errorf("failover rule %d fallback %d references unknown provider %q", i, j, fb.Provider)
			}
		}
		if fr.MaxAttempts < 0 {
			return fmt.Errorf("failover rule %d has negative max_attempts", i)
		}
	}

	// Validate load balancer strategy
	switch c.LoadBalancerConfig.Strategy {
	case "", "round_robin", "random", "weighted":
		// Valid
	default:
		return fmt.Errorf("unknown load balancer strategy: %q", c.LoadBalancerConfig.Strategy)
	}

	return nil
}

// GetTriggerStatuses returns the trigger statuses for a failover config.
func (fc *FailoverConfig) GetTriggerStatuses() []int {
	if len(fc.TriggerStatuses) > 0 {
		return fc.TriggerStatuses
	}
	return []int{429, 500, 502, 503, 504}
}

// GetMaxAttempts returns the max failover attempts.
func (fc *FailoverConfig) GetMaxAttempts() int {
	if fc.MaxAttempts > 0 {
		return fc.MaxAttempts
	}
	return 3
}

// ResolveModel resolves a model alias to its target model and provider override.
func (c *RouterConfig) ResolveModel(alias string) (targetModel, providerOverride string, err error) {
	if c == nil {
		return alias, "", nil
	}

	mc, ok := c.ModelRouting[alias]
	if !ok {
		// Not an alias, return as-is
		return alias, "", nil
	}

	return mc.TargetModel, mc.Provider, nil
}

// GetModelDefaults returns default parameters for a model alias.
func (c *RouterConfig) GetModelDefaults(alias string) map[string]interface{} {
	if c == nil {
		return nil
	}

	mc, ok := c.ModelRouting[alias]
	if !ok {
		return nil
	}

	return mc.Defaults
}
