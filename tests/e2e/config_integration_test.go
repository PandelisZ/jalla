// Package e2e provides end-to-end testing infrastructure for the Jalla service.
package e2e

import (
	"context"
	"testing"

	"github.com/pandelisz/jalla/internal/config"
	"github.com/pandelisz/jalla/internal/providers/router"
	"github.com/pandelisz/jalla/internal/types"
)

// TestConfig_ModelAliasResolution verifies that model aliases defined in config.toml
// are properly converted to router.ModelRouting and resolved by the router.
//
// This is a regression test for the bug where cfg.Models was not being properly
// converted to routerConfig.ModelRouting in cmd/server/main.go, causing model
// aliases defined in config.toml to be ignored.
func TestConfig_ModelAliasResolution(t *testing.T) {
	// Simulate loading a config.toml with model aliases
	// The config would look like:
	// [[models]]
	// name = "gpt-4o"
	// alias = "default"
	// provider = "openai"
	//
	// [[models]]
	// name = "claude-3-opus-20240229"
	// alias = "claude-opus"
	// provider = "anthropic"
	cfg := &config.Config{
		Models: []config.ModelConfig{
			{
				Name:     "gpt-4o",
				Alias:    "default",
				Provider: "openai",
			},
			{
				Name:     "claude-3-opus-20240229",
				Alias:    "claude-opus",
				Provider: "anthropic",
			},
			{
				Name:     "gpt-4.1-mini",
				Alias:    "fast",
				Provider: "openai",
			},
			{
				// Model without alias - should not be added to ModelRouting
				Name:     "gpt-3.5-turbo",
				Provider: "openai",
			},
		},
	}

	// Create router config the same way cmd/server/main.go does
	routerConfig := router.RouterConfig{
		ProviderConfigs: map[string]router.ProviderConfig{
			"openai":    {Name: "openai", Enabled: true},
			"anthropic": {Name: "anthropic", Enabled: true},
		},
		ModelRouting: make(map[string]router.ModelConfig),
	}

	// Populate model routing from configuration - THIS IS THE CRITICAL CODE PATH
	// This loop in cmd/server/main.go was the source of the bug
	for _, model := range cfg.Models {
		if model.Alias != "" {
			routerConfig.ModelRouting[model.Alias] = router.ModelConfig{
				Alias:       model.Alias,
				TargetModel: model.Name,
				Provider:    model.Provider,
				Defaults:    nil,
			}
		}
	}

	// Create mock providers
	openaiProv := &mockProvider{
		name:            "openai",
		supportedModels: []string{"gpt-4o", "gpt-4.1-mini", "gpt-3.5-turbo"},
	}
	anthropicProv := &mockProvider{
		name:            "anthropic",
		supportedModels: []string{"claude-3-opus-20240229"},
	}

	// Initialize router with the config
	provRouter, err := router.NewRouter(routerConfig, nil)
	if err != nil {
		t.Fatalf("Failed to create router: %v", err)
	}

	// Register providers
	if err := provRouter.Register(openaiProv); err != nil {
		t.Fatalf("Failed to register OpenAI provider: %v", err)
	}
	if err := provRouter.Register(anthropicProv); err != nil {
		t.Fatalf("Failed to register Anthropic provider: %v", err)
	}

	// Test 1: Verify that ResolveModel returns the correct target model for an alias
	t.Run("ResolveModel returns correct target for alias", func(t *testing.T) {
		tests := []struct {
			alias        string
			wantTarget   string
			wantProvider string
		}{
			{"default", "gpt-4o", "openai"},
			{"claude-opus", "claude-3-opus-20240229", "anthropic"},
			{"fast", "gpt-4.1-mini", "openai"},
			// Non-aliases should return as-is
			{"unknown-model", "unknown-model", ""},
		}

		for _, tt := range tests {
			t.Run(tt.alias, func(t *testing.T) {
				targetModel, providerOverride, err := provRouter.ResolveModel(tt.alias)
				if err != nil {
					t.Fatalf("ResolveModel failed for %q: %v", tt.alias, err)
				}
				if targetModel != tt.wantTarget {
					t.Errorf("ResolveModel(%q) target = %q, want %q", tt.alias, targetModel, tt.wantTarget)
				}
				if providerOverride != tt.wantProvider {
					t.Errorf("ResolveModel(%q) provider = %q, want %q", tt.alias, providerOverride, tt.wantProvider)
				}
			})
		}
	})

	// Test 2: Verify that using an alias in a request routes to the correct provider
	t.Run("Request with alias routes to correct provider", func(t *testing.T) {
		// Reset call counts
		openaiProv.ResetCallCount()
		anthropicProv.ResetCallCount()

		// Create request using the "default" alias (should route to OpenAI)
		req := &types.CreateResponseRequest{
			Model: "default", // Using alias
			Input: types.Input{Text: ptr("Test message")},
		}

		_, err := provRouter.CreateResponse(context.Background(), req)
		if err != nil {
			// Expected error since mock returns nil response, but it should route to OpenAI first
			t.Logf("Expected error from mock: %v", err)
		}

		// Verify OpenAI provider was called (alias was resolved and routed)
		if openaiProv.GetCallCount() == 0 {
			t.Error("Expected OpenAI provider to be called for 'default' alias, but it wasn't")
		}
		if anthropicProv.GetCallCount() != 0 {
			t.Errorf("Expected Anthropic provider to NOT be called for 'default' alias, but it was called %d times", anthropicProv.GetCallCount())
		}
	})

	// Test 3: Verify "claude-opus" alias routes to Anthropic
	t.Run("Claude alias routes to Anthropic provider", func(t *testing.T) {
		openaiProv.ResetCallCount()
		anthropicProv.ResetCallCount()

		req := &types.CreateResponseRequest{
			Model: "claude-opus", // Using alias
			Input: types.Input{Text: ptr("Test message")},
		}

		_, err := provRouter.CreateResponse(context.Background(), req)
		if err != nil {
			t.Logf("Expected error from mock: %v", err)
		}

		// Verify Anthropic provider was called
		if anthropicProv.GetCallCount() == 0 {
			t.Error("Expected Anthropic provider to be called for 'claude-opus' alias, but it wasn't")
		}
		if openaiProv.GetCallCount() != 0 {
			t.Errorf("Expected OpenAI provider to NOT be called for 'claude-opus' alias, but it was called %d times", openaiProv.GetCallCount())
		}
	})

	// Test 4: Verify model without alias is NOT in ModelRouting
	t.Run("Model without alias not in routing table", func(t *testing.T) {
		// gpt-3.5-turbo has no alias, so it shouldn't be in ModelRouting
		if _, ok := routerConfig.ModelRouting["gpt-3.5-turbo"]; ok {
			t.Error("Model without alias should not be in ModelRouting, but it was found")
		}

		// But it should still be routable directly (as the raw model name)
		target, provider, err := provRouter.ResolveModel("gpt-3.5-turbo")
		if err != nil {
			t.Fatalf("ResolveModel failed: %v", err)
		}
		if target != "gpt-3.5-turbo" {
			t.Errorf("Expected raw model name to pass through, got %q", target)
		}
		if provider != "" {
			t.Errorf("Expected no provider override for raw model, got %q", provider)
		}
	})

	// Test 5: Verify router config was properly populated from cfg.Models
	t.Run("Router config properly populated from config", func(t *testing.T) {
		// Check that ModelRouting has the expected entries
		expectedAliases := map[string]router.ModelConfig{
			"default": {
				Alias:       "default",
				TargetModel: "gpt-4o",
				Provider:    "openai",
			},
			"claude-opus": {
				Alias:       "claude-opus",
				TargetModel: "claude-3-opus-20240229",
				Provider:    "anthropic",
			},
			"fast": {
				Alias:       "fast",
				TargetModel: "gpt-4.1-mini",
				Provider:    "openai",
			},
		}

		if len(routerConfig.ModelRouting) != len(expectedAliases) {
			t.Errorf("Expected %d model routing entries, got %d", len(expectedAliases), len(routerConfig.ModelRouting))
		}

		for alias, expected := range expectedAliases {
			mc, ok := routerConfig.ModelRouting[alias]
			if !ok {
				t.Errorf("Expected alias %q to be in ModelRouting, but it wasn't", alias)
				continue
			}
			if mc.Alias != expected.Alias {
				t.Errorf("Alias %q: expected Alias=%q, got %q", alias, expected.Alias, mc.Alias)
			}
			if mc.TargetModel != expected.TargetModel {
				t.Errorf("Alias %q: expected TargetModel=%q, got %q", alias, expected.TargetModel, mc.TargetModel)
			}
			if mc.Provider != expected.Provider {
				t.Errorf("Alias %q: expected Provider=%q, got %q", alias, expected.Provider, mc.Provider)
			}
		}
	})
}

// TestConfig_EmptyModels verifies behavior when no models are configured
func TestConfig_EmptyModels(t *testing.T) {
	cfg := &config.Config{
		Models: []config.ModelConfig{},
	}

	routerConfig := router.RouterConfig{
		ProviderConfigs: map[string]router.ProviderConfig{
			"openai": {Name: "openai", Enabled: true},
		},
		ModelRouting: make(map[string]router.ModelConfig),
	}

	// Populate model routing (should be empty)
	for _, model := range cfg.Models {
		if model.Alias != "" {
			routerConfig.ModelRouting[model.Alias] = router.ModelConfig{
				Alias:       model.Alias,
				TargetModel: model.Name,
				Provider:    model.Provider,
				Defaults:    nil,
			}
		}
	}

	if len(routerConfig.ModelRouting) != 0 {
		t.Errorf("Expected empty ModelRouting for empty Models config, got %d entries", len(routerConfig.ModelRouting))
	}

	// Router should still work for direct model names
	provRouter, err := router.NewRouter(routerConfig, nil)
	if err != nil {
		t.Fatalf("Failed to create router: %v", err)
	}

	mockProv := &mockProvider{
		name:            "openai",
		supportedModels: []string{"gpt-4"},
	}
	provRouter.Register(mockProv)

	// Direct model name should still work
	target, _, err := provRouter.ResolveModel("gpt-4")
	if err != nil {
		t.Fatalf("ResolveModel failed: %v", err)
	}
	if target != "gpt-4" {
		t.Errorf("Expected direct model name to pass through, got %q", target)
	}
}
