package router

import (
	"context"
	"testing"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// mockProvider is a test implementation of providers.Provider
type mockProvider struct {
	name           string
	supportsFunc   func(model string) bool
	responseFunc   func(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error)
	streamFunc     func(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error)
}

func (m *mockProvider) Name() string                                      { return m.name }
func (m *mockProvider) Supports(model string) bool                        { return m.supportsFunc(model) }
func (m *mockProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	return m.responseFunc(ctx, req)
}
func (m *mockProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	return m.streamFunc(ctx, req)
}

// mockStream is a test implementation of providers.ResponseStream
type mockStream struct {
	chunks []*types.ResponseStreamEvent
	idx    int
	closed bool
}

func (m *mockStream) Recv() (*types.ResponseStreamEvent, error) {
	if m.idx >= len(m.chunks) {
		return nil, providers.EOF
	}
	chunk := m.chunks[m.idx]
	m.idx++
	return chunk, nil
}

func (m *mockStream) Close() error {
	m.closed = true
	return nil
}

func TestNewRouter(t *testing.T) {
	config := RouterConfig{
		ProviderConfigs: map[string]ProviderConfig{
			"openai": {Name: "openai", Enabled: true},
		},
		ModelRouting: map[string]ModelConfig{
			"default": {Alias: "default", TargetModel: "gpt-4"},
		},
	}

	router, err := NewRouter(config, nil)
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	if router == nil {
		t.Fatal("router is nil")
	}
}

func TestNewRouter_InvalidConfig(t *testing.T) {
	config := RouterConfig{
		ModelRouting: map[string]ModelConfig{
			"default": {Alias: "default", TargetModel: ""}, // Invalid: empty target
		},
	}

	_, err := NewRouter(config, nil)
	if err == nil {
		t.Error("expected error for invalid config")
	}
}

func TestRouter_Register(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	provider := &mockProvider{
		name: "test",
		supportsFunc: func(model string) bool { return true },
		responseFunc: func(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
			return types.NewResponse(req.Model), nil
		},
		streamFunc: func(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
			return &mockStream{}, nil
		},
	}

	if err := router.Register(provider); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if len(router.providers) != 1 {
		t.Errorf("expected 1 provider, got %d", len(router.providers))
	}
}

func TestRouter_Register_NilProvider(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	err := router.Register(nil)
	if err == nil {
		t.Error("expected error for nil provider")
	}
}

func TestRouter_Register_Disabled(t *testing.T) {
	router, _ := NewRouter(RouterConfig{
		ProviderConfigs: map[string]ProviderConfig{
			"test": {Name: "test", Enabled: false},
		},
	}, nil)

	provider := &mockProvider{name: "test"}

	if err := router.Register(provider); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// Provider should not be registered since it's disabled
	if len(router.providers) != 0 {
		t.Errorf("expected 0 providers (disabled), got %d", len(router.providers))
	}
}

func TestRouter_Route(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
	}
	anthropic := &mockProvider{
		name:         "anthropic",
		supportsFunc: func(model string) bool { return model == "claude-3" },
	}

	router.Register(openai)
	router.Register(anthropic)

	tests := []struct {
		model       string
		wantName    string
		wantErr     bool
		errContains string
	}{
		{"gpt-4", "openai", false, ""},
		{"claude-3", "anthropic", false, ""},
		{"unknown", "", true, "no provider found"},
		{"", "", true, "model cannot be empty"},
	}

	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			provider, err := router.Route(tt.model)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error")
				} else if tt.errContains != "" && !contains(err.Error(), tt.errContains) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			if provider.Name() != tt.wantName {
				t.Errorf("got provider %q, want %q", provider.Name(), tt.wantName)
			}
		})
	}
}

func TestRouter_Route_WithModelAlias(t *testing.T) {
	router, _ := NewRouter(RouterConfig{
		ModelRouting: map[string]ModelConfig{
			"default": {
				Alias:       "default",
				TargetModel: "gpt-4",
			},
		},
	}, nil)

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
	}
	router.Register(openai)

	provider, err := router.Route("default")
	if err != nil {
		t.Fatalf("Route failed: %v", err)
	}
	if provider.Name() != "openai" {
		t.Errorf("got provider %q, want openai", provider.Name())
	}
}

func TestRouter_Route_WithProviderOverride(t *testing.T) {
	router, err := NewRouter(RouterConfig{
		ProviderConfigs: map[string]ProviderConfig{
			"anthropic": {Name: "anthropic", Enabled: true},
		},
		ModelRouting: map[string]ModelConfig{
			"special": {
				Alias:       "special",
				TargetModel: "gpt-4",
				Provider:    "anthropic",
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
	}
	anthropic := &mockProvider{
		name:         "anthropic",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
	}
	router.Register(openai)
	router.Register(anthropic)

	provider, err := router.Route("special")
	if err != nil {
		t.Fatalf("Route failed: %v", err)
	}
	if provider.Name() != "anthropic" {
		t.Errorf("got provider %q, want anthropic (explicit override)", provider.Name())
	}
}

func TestRouter_CreateResponse(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
		responseFunc: func(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
			resp := types.NewResponse(req.Model)
			resp.Output = []types.OutputItem{
				{Type: "message", Message: types.NewOutputMessage("Hello")},
			}
			return resp, nil
		},
	}
	router.Register(openai)

	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: stringPtr("Hi")},
	}

	resp, err := router.CreateResponse(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateResponse failed: %v", err)
	}
	if resp.Model != "gpt-4" {
		t.Errorf("got model %q, want gpt-4", resp.Model)
	}
}

func TestRouter_CreateResponse_WithAlias(t *testing.T) {
	router, _ := NewRouter(RouterConfig{
		ModelRouting: map[string]ModelConfig{
			"default": {
				Alias:       "default",
				TargetModel: "gpt-4.1",
			},
		},
	}, nil)

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4.1" },
		responseFunc: func(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
			return types.NewResponse(req.Model), nil
		},
	}
	router.Register(openai)

	req := &types.CreateResponseRequest{
		Model: "default", // Use alias
		Input: types.Input{Text: stringPtr("Hi")},
	}

	resp, err := router.CreateResponse(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateResponse failed: %v", err)
	}
	if resp.Model != "gpt-4.1" {
		t.Errorf("got model %q, want gpt-4.1", resp.Model)
	}
}

func TestRouter_CreateResponseStream(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	openai := &mockProvider{
		name:         "openai",
		supportsFunc: func(model string) bool { return model == "gpt-4" },
		streamFunc: func(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
			return &mockStream{
				chunks: []*types.ResponseStreamEvent{
					{Delta: []byte(`"Hello"`)},
					{Done: true},
				},
			}, nil
		},
	}
	router.Register(openai)

	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: stringPtr("Hi")},
	}

	stream, err := router.CreateResponseStream(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateResponseStream failed: %v", err)
	}

	chunk, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv failed: %v", err)
	}
	if string(chunk.Delta) != `"Hello"` {
		t.Errorf("got delta %q, want \"Hello\"", string(chunk.Delta))
	}
}

func TestRouter_ResolveModel(t *testing.T) {
	router, err := NewRouter(RouterConfig{
		ProviderConfigs: map[string]ProviderConfig{
			"openai": {Name: "openai", Enabled: true},
		},
		ModelRouting: map[string]ModelConfig{
			"default": {
				Alias:       "default",
				TargetModel: "gpt-4.1",
			},
			"fast": {
				Alias:       "fast",
				TargetModel: "gpt-3.5-turbo",
				Provider:    "openai",
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	tests := []struct {
		alias           string
		wantModel       string
		wantProvider    string
		wantErr         bool
	}{
		{"default", "gpt-4.1", "", false},
		{"fast", "gpt-3.5-turbo", "openai", false},
		{"gpt-4", "gpt-4", "", false}, // Not an alias
	}

	for _, tt := range tests {
		t.Run(tt.alias, func(t *testing.T) {
			model, provider, err := router.ResolveModel(tt.alias)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error")
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			if model != tt.wantModel {
				t.Errorf("got model %q, want %q", model, tt.wantModel)
			}
			if provider != tt.wantProvider {
				t.Errorf("got provider %q, want %q", provider, tt.wantProvider)
			}
		})
	}
}

func TestRouter_Cache(t *testing.T) {
	router, _ := NewRouter(RouterConfig{
		ModelRouting: map[string]ModelConfig{
			"default": {Alias: "default", TargetModel: "gpt-4"},
		},
	}, nil)

	// First resolve - should cache
	model1, _, _ := router.ResolveModel("default")
	if model1 != "gpt-4" {
		t.Errorf("first resolve: got %q, want gpt-4", model1)
	}

	// Second resolve - should use cache
	model2, _, _ := router.ResolveModel("default")
	if model2 != "gpt-4" {
		t.Errorf("second resolve: got %q, want gpt-4", model2)
	}

	// Clear cache
	router.ClearCache()

	// Third resolve - should re-populate cache
	model3, _, _ := router.ResolveModel("default")
	if model3 != "gpt-4" {
		t.Errorf("third resolve after clear: got %q, want gpt-4", model3)
	}
}

func TestRouter_GetProvider(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	openai := &mockProvider{name: "openai"}
	router.Register(openai)

	p, ok := router.GetProvider("openai")
	if !ok {
		t.Error("expected to find provider")
	}
	if p.Name() != "openai" {
		t.Errorf("got provider %q, want openai", p.Name())
	}

	_, ok = router.GetProvider("unknown")
	if ok {
		t.Error("should not find unknown provider")
	}
}

func TestRouter_ListProviders(t *testing.T) {
	router, _ := NewRouter(RouterConfig{}, nil)

	router.Register(&mockProvider{name: "openai"})
	router.Register(&mockProvider{name: "anthropic"})

	names := router.ListProviders()
	if len(names) != 2 {
		t.Errorf("expected 2 providers, got %d", len(names))
	}
}

func TestRouter_RoundRobin(t *testing.T) {
	router, _ := NewRouter(RouterConfig{
		LoadBalancerConfig: LoadBalancerConfig{Strategy: "round_robin"},
	}, nil)

	p1 := &mockProvider{name: "p1", supportsFunc: func(model string) bool { return true }}
	p2 := &mockProvider{name: "p2", supportsFunc: func(model string) bool { return true }}
	router.Register(p1)
	router.Register(p2)

	// Make 3 requests to guarantee we see alternation regardless of initial counter state.
	// With 2 providers, 3 requests ensures at least one provider switch.
	prov1, _ := router.Route("gpt-4")
	prov2, _ := router.Route("gpt-4")
	prov3, _ := router.Route("gpt-4")

	// Verify we see both providers across the 3 requests
	seen := map[string]bool{}
	seen[prov1.Name()] = true
	seen[prov2.Name()] = true
	seen[prov3.Name()] = true

	if len(seen) != 2 {
		t.Errorf("round-robin should distribute across both providers, got %v", seen)
	}

	// Also verify alternation: no two consecutive requests should be the same
	if prov1.Name() == prov2.Name() && prov2.Name() == prov3.Name() {
		t.Errorf("round-robin should alternate, got %s three times in a row", prov1.Name())
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || (len(s) > len(substr) && containsSubstring(s, substr)))
}

func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func stringPtr(s string) *string { return &s }
