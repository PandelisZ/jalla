package config

import "time"

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	BindAddr    string `mapstructure:"bind_addr"`
	RequireAuth bool   `mapstructure:"require_auth"`
}

// StoreConfig holds caching/store settings.
type StoreConfig struct {
	Backend   string `mapstructure:"backend"`
	URL       string `mapstructure:"url"`
	TTL       int    `mapstructure:"ttl_secs"`
	KeyPrefix string `mapstructure:"key_prefix"`
}

// ProviderBackendConfig holds settings for a single provider backend.
type ProviderBackendConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	BaseURL    string `mapstructure:"base_url"`
	APIKeyEnv  string `mapstructure:"api_key_env"`
	ChatPath   string `mapstructure:"chat_completions_path"`
	ModelsPath string `mapstructure:"models_path"`
}

// ProviderConfig holds all provider backends.
type ProviderConfig struct {
	OpenAI      ProviderBackendConfig `mapstructure:"openai"`
	Anthropic   ProviderBackendConfig `mapstructure:"anthropic"`
	Google      ProviderBackendConfig `mapstructure:"google"`
	OpenRouter  ProviderBackendConfig `mapstructure:"openrouter"`
}

// ModelConfig defines a model alias and its routing.
type ModelConfig struct {
	Name             string `mapstructure:"name"`
	Alias            string `mapstructure:"alias"`
	Provider         string `mapstructure:"provider"`
	ChatCompletions  bool   `mapstructure:"chat_completions"`
}

// FailoverBackend defines a failover target with status codes.
type FailoverBackend struct {
	Provider   string `mapstructure:"provider"`
	StatusCodes []int  `mapstructure:"status_codes"`
}

// FailoverRule defines failover behavior for a model alias.
type FailoverRule struct {
	Alias      string            `mapstructure:"alias"`
	Primary    string            `mapstructure:"primary"`
	Failover   []FailoverBackend `mapstructure:"failover"`
}

// PricingEntry holds pricing for a specific model.
type PricingEntry struct {
	Name                  string  `mapstructure:"name"`
	InputPerMTokUSD       float64 `mapstructure:"input_per_mtok_usd"`
	CachedInputPerMTokUSD float64 `mapstructure:"cached_input_per_mtok_usd"`
	OutputPerMTokUSD      float64 `mapstructure:"output_per_mtok_usd"`
}

// PricingConfig holds all pricing entries.
type PricingConfig struct {
	Models []PricingEntry `mapstructure:"models"`
}

// Config is the root configuration structure.
type Config struct {
	Server    ServerConfig    `mapstructure:"server"`
	Store     StoreConfig     `mapstructure:"store"`
	Providers ProviderConfig  `mapstructure:"providers"`
	Models    []ModelConfig   `mapstructure:"model"`
	Failover  []FailoverRule  `mapstructure:"failover"`
	Pricing   PricingConfig   `mapstructure:"pricing"`
}

// StoreTTL returns the store TTL as a time.Duration.
func (c *Config) StoreTTL() time.Duration {
	return time.Duration(c.Store.TTL) * time.Second
}
