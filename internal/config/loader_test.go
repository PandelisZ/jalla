package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig_ModelAliasLoading(t *testing.T) {
	// Create a temporary config file with [[model]] syntax
	configContent := `
[server]
bind_addr = "0.0.0.0:8787"
require_auth = false

[store]
backend = "memory"

[[model]]
name = "gpt-4.1-mini"
alias = "default"
provider = "openai"

[[model]]
name = "claude-sonnet-4-6"
alias = "reasoning"
provider = "anthropic"
`

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test_config.toml")

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	// Verify that model aliases are loaded
	if len(cfg.Models) == 0 {
		t.Errorf("Models should not be empty - mapstructure tag mismatch may be preventing loading")
	}

	if len(cfg.Models) != 2 {
		t.Errorf("Expected 2 models, got %d", len(cfg.Models))
	}

	// Verify first model
	if len(cfg.Models) > 0 {
		if cfg.Models[0].Name != "gpt-4.1-mini" {
			t.Errorf("Expected first model name 'gpt-4.1-mini', got '%s'", cfg.Models[0].Name)
		}
		if cfg.Models[0].Alias != "default" {
			t.Errorf("Expected first model alias 'default', got '%s'", cfg.Models[0].Alias)
		}
		if cfg.Models[0].Provider != "openai" {
			t.Errorf("Expected first model provider 'openai', got '%s'", cfg.Models[0].Provider)
		}
	}

	// Verify second model
	if len(cfg.Models) > 1 {
		if cfg.Models[1].Name != "claude-sonnet-4-6" {
			t.Errorf("Expected second model name 'claude-sonnet-4-6', got '%s'", cfg.Models[1].Name)
		}
		if cfg.Models[1].Alias != "reasoning" {
			t.Errorf("Expected second model alias 'reasoning', got '%s'", cfg.Models[1].Alias)
		}
	}
}

func TestLoadConfig_ExistingConfigFiles(t *testing.T) {
	// Test loading the actual config.toml in the repo
	cfg, err := LoadConfig("../../config.toml")
	if err != nil {
		t.Fatalf("Failed to load config.toml: %v", err)
	}

	if len(cfg.Models) == 0 {
		t.Errorf("config.toml: Models should not be empty - found %d models", len(cfg.Models))
	} else {
		t.Logf("config.toml: Successfully loaded %d model(s)", len(cfg.Models))
		for i, m := range cfg.Models {
			t.Logf("  Model %d: name=%s, alias=%s, provider=%s", i, m.Name, m.Alias, m.Provider)
		}
	}

	// Test loading config.example.toml
	cfg2, err := LoadConfig("../../config.example.toml")
	if err != nil {
		t.Fatalf("Failed to load config.example.toml: %v", err)
	}

	if len(cfg2.Models) == 0 {
		t.Errorf("config.example.toml: Models should not be empty - found %d models", len(cfg2.Models))
	} else {
		t.Logf("config.example.toml: Successfully loaded %d model(s)", len(cfg2.Models))
		for i, m := range cfg2.Models {
			t.Logf("  Model %d: name=%s, alias=%s, provider=%s", i, m.Name, m.Alias, m.Provider)
		}
	}
}
