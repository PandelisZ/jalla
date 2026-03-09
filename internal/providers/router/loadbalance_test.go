package router

import (
	"context"
	"testing"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// mockProviderForLB is a simple mock for load balancer tests
type mockProviderForLB struct {
	name string
}

func (m *mockProviderForLB) Name() string                                               { return m.name }
func (m *mockProviderForLB) Supports(model string) bool                                 { return true }
func (m *mockProviderForLB) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	return nil, nil
}
func (m *mockProviderForLB) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	return nil, nil
}

func TestRoundRobinBalancer(t *testing.T) {
	balancer := NewRoundRobinBalancer()

	p1 := &mockProviderForLB{name: "p1"}
	p2 := &mockProviderForLB{name: "p2"}
	p3 := &mockProviderForLB{name: "p3"}

	providers := []providers.Provider{p1, p2, p3}

	// Should cycle through providers
	selected := []string{
		balancer.Select(providers).Name(),
		balancer.Select(providers).Name(),
		balancer.Select(providers).Name(),
		balancer.Select(providers).Name(),
	}

	// First 3 should be p1, p2, p3
	if selected[0] != "p1" || selected[1] != "p2" || selected[2] != "p3" {
		t.Errorf("round robin order wrong: %v", selected[:3])
	}

	// 4th should wrap around to p1
	if selected[3] != "p1" {
		t.Errorf("expected wrap around to p1, got %s", selected[3])
	}
}

func TestRoundRobinBalancer_Empty(t *testing.T) {
	balancer := NewRoundRobinBalancer()

	result := balancer.Select([]providers.Provider{})
	if result != nil {
		t.Error("expected nil for empty providers")
	}
}

func TestRandomBalancer(t *testing.T) {
	balancer := NewRandomBalancer()

	p1 := &mockProviderForLB{name: "p1"}
	p2 := &mockProviderForLB{name: "p2"}

	providers := []providers.Provider{p1, p2}

	// Run multiple times to ensure we get valid results
	for i := 0; i < 10; i++ {
		result := balancer.Select(providers)
		if result == nil {
			t.Error("expected non-nil result")
		}
		name := result.Name()
		if name != "p1" && name != "p2" {
			t.Errorf("unexpected provider: %s", name)
		}
	}
}

func TestRandomBalancer_Empty(t *testing.T) {
	balancer := NewRandomBalancer()

	result := balancer.Select([]providers.Provider{})
	if result != nil {
		t.Error("expected nil for empty providers")
	}
}

func TestWeightedBalancer(t *testing.T) {
	p1 := &mockProviderForLB{name: "p1"}
	p2 := &mockProviderForLB{name: "p2"}

	entries := []WeightedEntry{
		{Provider: p1, Weight: 70},
		{Provider: p2, Weight: 30},
	}

	balancer := NewWeightedBalancer(entries)

	// Run many times to verify distribution
	p1Count := 0
	p2Count := 0
	iterations := 1000

	for i := 0; i < iterations; i++ {
		result := balancer.Select([]providers.Provider{p1, p2})
		if result == nil {
			t.Fatal("expected non-nil result")
		}
		if result.Name() == "p1" {
			p1Count++
		} else {
			p2Count++
		}
	}

	// p1 should be selected roughly 70% of the time
	// Allow some tolerance for randomness
	p1Ratio := float64(p1Count) / float64(iterations)
	if p1Ratio < 0.6 || p1Ratio > 0.8 {
		t.Errorf("p1 selection ratio %f outside expected range (0.6-0.8)", p1Ratio)
	}
}

func TestWeightedBalancer_NoWeights(t *testing.T) {
	p1 := &mockProviderForLB{name: "p1"}
	p2 := &mockProviderForLB{name: "p2"}

	// Empty entries - should fall back to random
	balancer := NewWeightedBalancer([]WeightedEntry{})

	providers := []providers.Provider{p1, p2}
	result := balancer.Select(providers)
	if result == nil {
		t.Error("expected non-nil result")
	}
}

func TestWeightedBalancer_Empty(t *testing.T) {
	balancer := NewWeightedBalancer([]WeightedEntry{})

	result := balancer.Select([]providers.Provider{})
	if result != nil {
		t.Error("expected nil for empty providers")
	}
}

func TestNewBalancer(t *testing.T) {
	tests := []struct {
		strategy string
		wantType string
	}{
		{"round_robin", "*router.RoundRobinBalancer"},
		{"random", "*router.RandomBalancer"},
		{"weighted", "*router.WeightedBalancer"},
		{"", "*router.RoundRobinBalancer"}, // Default
	}

	for _, tt := range tests {
		t.Run(tt.strategy, func(t *testing.T) {
			config := LoadBalancerConfig{Strategy: tt.strategy}
			balancer := NewBalancer(config, nil)
			if balancer == nil {
				t.Error("expected non-nil balancer")
			}
		})
	}
}

func TestNewBalancer_UnknownStrategy(t *testing.T) {
	config := RouterConfig{
		LoadBalancerConfig: LoadBalancerConfig{Strategy: "unknown"},
	}

	_, err := NewRouter(config, nil)
	if err == nil {
		t.Error("expected error for unknown strategy")
	}
}
