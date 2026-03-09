package router

import (
	"context"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandelisz/jalla/internal/providers"
)

// LoadBalancer selects a provider from a list of candidates.
type LoadBalancer interface {
	// Select chooses a provider from the given list.
	// Returns nil if no healthy providers are available.
	Select(providers []providers.Provider) providers.Provider
}

// RoundRobinBalancer implements round-robin load balancing.
type RoundRobinBalancer struct {
	counter *uint64
}

// NewRoundRobinBalancer creates a new round-robin balancer.
func NewRoundRobinBalancer() *RoundRobinBalancer {
	return &RoundRobinBalancer{counter: new(uint64)}
}

// Select chooses a provider using round-robin.
func (b *RoundRobinBalancer) Select(providers []providers.Provider) providers.Provider {
	if len(providers) == 0 {
		return nil
	}

	idx := atomic.AddUint64(b.counter, 1) - 1
	return providers[idx%uint64(len(providers))]
}

// RandomBalancer implements random load balancing.
type RandomBalancer struct {
	rng *rand.Rand
	mu  sync.Mutex
}

// NewRandomBalancer creates a new random balancer.
func NewRandomBalancer() *RandomBalancer {
	return &RandomBalancer{
		rng: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Select chooses a provider randomly.
func (b *RandomBalancer) Select(providers []providers.Provider) providers.Provider {
	if len(providers) == 0 {
		return nil
	}

	b.mu.Lock()
	idx := b.rng.Intn(len(providers))
	b.mu.Unlock()

	return providers[idx]
}

// WeightedEntry represents a provider with its weight.
type WeightedEntry struct {
	Provider providers.Provider
	Weight   int
}

// WeightedBalancer implements weighted random load balancing.
type WeightedBalancer struct {
	entries []WeightedEntry
	total   int
	rng     *rand.Rand
	mu      sync.Mutex
}

// NewWeightedBalancer creates a new weighted balancer.
func NewWeightedBalancer(entries []WeightedEntry) *WeightedBalancer {
	total := 0
	filtered := make([]WeightedEntry, 0, len(entries))
	
	for _, e := range entries {
		if e.Weight > 0 && e.Provider != nil {
			filtered = append(filtered, e)
			total += e.Weight
		}
	}

	return &WeightedBalancer{
		entries: filtered,
		total:   total,
		rng:     rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// Select chooses a provider based on weights.
func (b *WeightedBalancer) Select(providers []providers.Provider) providers.Provider {
	if b.total == 0 || len(b.entries) == 0 {
		// Fall back to random if no weights
		if len(providers) == 0 {
			return nil
		}
		b.mu.Lock()
		idx := b.rng.Intn(len(providers))
		b.mu.Unlock()
		return providers[idx]
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	pick := b.rng.Intn(b.total)
	cumulative := 0

	for _, entry := range b.entries {
		cumulative += entry.Weight
		if pick < cumulative {
			return entry.Provider
		}
	}

	// Should never reach here, but return the last entry just in case
	if len(b.entries) > 0 {
		return b.entries[len(b.entries)-1].Provider
	}
	return nil
}

// HealthChecker checks if providers are healthy.
type HealthChecker interface {
	// Check returns true if the provider is healthy.
	Check(ctx context.Context, p providers.Provider) bool
	
	// Start begins background health checking.
	Start(ctx context.Context)
	
	// IsHealthy returns the current health status of a provider.
	IsHealthy(p providers.Provider) bool
}

// SimpleHealthChecker implements basic health checking.
type SimpleHealthChecker struct {
	mu         sync.RWMutex
	healthy    map[string]bool
	interval   time.Duration
	timeout    time.Duration
	checkFunc  func(ctx context.Context, p providers.Provider) bool
}

// NewSimpleHealthChecker creates a new health checker.
func NewSimpleHealthChecker(interval, timeout time.Duration) *SimpleHealthChecker {
	return &SimpleHealthChecker{
		healthy:  make(map[string]bool),
		interval: interval,
		timeout:  timeout,
		checkFunc: defaultHealthCheck,
	}
}

// WithCheckFunc sets a custom health check function.
func (h *SimpleHealthChecker) WithCheckFunc(fn func(ctx context.Context, p providers.Provider) bool) *SimpleHealthChecker {
	h.checkFunc = fn
	return h
}

// Check performs a single health check.
func (h *SimpleHealthChecker) Check(ctx context.Context, p providers.Provider) bool {
	if p == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	healthy := h.checkFunc(ctx, p)
	
	h.mu.Lock()
	h.healthy[p.Name()] = healthy
	h.mu.Unlock()

	return healthy
}

// Start begins background health checking.
func (h *SimpleHealthChecker) Start(ctx context.Context) {
	ticker := time.NewTicker(h.interval)
	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
				// Health checks are triggered by external code
			}
		}
	}()
}

// IsHealthy returns the current health status.
func (h *SimpleHealthChecker) IsHealthy(p providers.Provider) bool {
	if p == nil {
		return false
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	
	// Default to healthy if not checked yet
	healthy, ok := h.healthy[p.Name()]
	if !ok {
		return true
	}
	return healthy
}

// FilterHealthy returns only healthy providers from the list.
func FilterHealthy(checker HealthChecker, provs []providers.Provider) []providers.Provider {
	if checker == nil {
		return provs
	}

	healthy := make([]providers.Provider, 0, len(provs))
	for _, p := range provs {
		if checker.IsHealthy(p) {
			healthy = append(healthy, p)
		}
	}
	return healthy
}

// defaultHealthCheck is the default health check implementation.
// It always returns true as a placeholder.
func defaultHealthCheck(ctx context.Context, p providers.Provider) bool {
	// In a real implementation, this would make a lightweight API call
	// to verify the provider is responsive.
	return true
}

// NewBalancer creates a load balancer based on the configuration.
func NewBalancer(config LoadBalancerConfig, providerConfigs map[string]ProviderConfig) LoadBalancer {
	switch config.Strategy {
	case "random":
		return NewRandomBalancer()
	case "weighted":
		// Build weighted entries from provider configs
		entries := make([]WeightedEntry, 0, len(providerConfigs))
		for _, pc := range providerConfigs {
			if pc.Enabled && pc.Weight > 0 {
				// Note: Provider reference will be set later by the router
				entries = append(entries, WeightedEntry{Weight: pc.Weight})
			}
		}
		return NewWeightedBalancer(entries)
	case "round_robin", "":
		fallthrough
	default:
		return NewRoundRobinBalancer()
	}
}
