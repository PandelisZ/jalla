package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// LoadConfig loads configuration from the specified path.
// If path is empty, it uses environment variables and defaults.
func LoadConfig(path string) (*Config, error) {
	v := viper.New()

	// Set defaults
	setDefaults(v)

	// Configure environment variable handling
	v.SetEnvPrefix("JALLA")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Load from file if path provided
	if path != "" {
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	}

	// Unmarshal into struct
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Validate configuration
	if err := validate(&cfg); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return &cfg, nil
}

// setDefaults sets default configuration values.
func setDefaults(v *viper.Viper) {
	// Server defaults
	v.SetDefault("server.bind_addr", ":8080")
	v.SetDefault("server.require_auth", true)

	// Store defaults
	v.SetDefault("store.backend", "memory")
	v.SetDefault("store.ttl_secs", 3600)
	v.SetDefault("store.key_prefix", "jalla")

	// Provider defaults - OpenAI
	v.SetDefault("providers.openai.enabled", false)
	v.SetDefault("providers.openai.base_url", "https://api.openai.com/v1")
	v.SetDefault("providers.openai.api_key_env", "OPENAI_API_KEY")
	v.SetDefault("providers.openai.chat_completions_path", "/chat/completions")
	v.SetDefault("providers.openai.models_path", "/models")

	// Provider defaults - Anthropic
	v.SetDefault("providers.anthropic.enabled", false)
	v.SetDefault("providers.anthropic.base_url", "https://api.anthropic.com/v1")
	v.SetDefault("providers.anthropic.api_key_env", "ANTHROPIC_API_KEY")
	v.SetDefault("providers.anthropic.chat_completions_path", "/messages")
	v.SetDefault("providers.anthropic.models_path", "/models")

	// Provider defaults - Google
	v.SetDefault("providers.google.enabled", false)
	v.SetDefault("providers.google.base_url", "")
	v.SetDefault("providers.google.api_key_env", "GOOGLE_API_KEY")
	v.SetDefault("providers.google.chat_completions_path", "/models")
	v.SetDefault("providers.google.models_path", "/models")

	// Provider defaults - OpenRouter
	v.SetDefault("providers.openrouter.enabled", false)
	v.SetDefault("providers.openrouter.base_url", "https://openrouter.ai/api/v1")
	v.SetDefault("providers.openrouter.api_key_env", "OPENROUTER_API_KEY")
	v.SetDefault("providers.openrouter.chat_completions_path", "/chat/completions")
	v.SetDefault("providers.openrouter.models_path", "/models")
}

// validate performs basic validation of the configuration.
func validate(cfg *Config) error {
	if cfg.Server.BindAddr == "" {
		return fmt.Errorf("server.bind_addr cannot be empty")
	}

	// Validate store backend
	validBackends := map[string]bool{"memory": true, "valkey": true, "redis": true}
	if !validBackends[cfg.Store.Backend] {
		return fmt.Errorf("invalid store backend: %s (must be memory, valkey, or redis)", cfg.Store.Backend)
	}

	// If valkey/redis backend is used, URL is required
	if (cfg.Store.Backend == "valkey" || cfg.Store.Backend == "redis") && cfg.Store.URL == "" {
		return fmt.Errorf("store.url is required when using %s backend", cfg.Store.Backend)
	}

	return nil
}
