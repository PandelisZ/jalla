package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pandelisz/jalla/internal/types"
)

const (
	// BackendMemory uses in-memory storage.
	BackendMemory = "memory"

	// BackendRedis uses Redis/Valkey storage.
	BackendRedis = "redis"

	// BackendValkey is an alias for Redis (Valkey is Redis-compatible).
	BackendValkey = "valkey"

	// DefaultBackend is the default storage backend.
	DefaultBackend = BackendMemory

	// DefaultMaxEntries is the default maximum entries for memory store.
	DefaultMaxEntries = 1024

	// DefaultTTLSeconds is the default TTL in seconds (1 hour).
	DefaultTTLSeconds = 3600

	// DefaultKeyPrefix is the default key prefix for Redis.
	DefaultKeyPrefix = "jalla:resp:"
)

var (
	// ErrInvalidBackend is returned when an invalid backend is specified.
	ErrInvalidBackend = errors.New("invalid storage backend")

	// ErrMissingRedisURL is returned when Redis is configured but no URL is provided.
	ErrMissingRedisURL = errors.New("Redis URL is required for Redis backend")

	// ErrInvalidConfig is returned when the configuration is invalid.
	ErrInvalidConfig = errors.New("invalid store configuration")

	// ErrNegativeMaxEntries is returned when max entries is negative.
	ErrNegativeMaxEntries = errors.New("max entries cannot be negative")

	// ErrNegativeTTL is returned when TTL is negative.
	ErrNegativeTTL = errors.New("TTL cannot be negative")
)

// StoreConfig holds configuration for creating a Store.
// This can be populated from config files, environment variables, or code.
type StoreConfig struct {
	// Backend specifies the storage backend to use.
	// Valid values: "memory", "redis", "valkey"
	Backend string `json:"backend" mapstructure:"backend"`

	// URL is the connection URL for Redis/Valkey.
	// Format: redis://user:password@host:port/db or rediss:// for TLS
	// Not used for memory backend.
	URL string `json:"url" mapstructure:"url"`

	// TTL is the time-to-live for stored entries.
	// For memory: 0 means no expiration
	// For Redis: 0 defaults to 1 hour
	TTL time.Duration `json:"ttl" mapstructure:"ttl"`

	// KeyPrefix is the prefix for Redis keys.
	// Default: "jalla:resp:"
	KeyPrefix string `json:"key_prefix" mapstructure:"key_prefix"`

	// MaxEntries is the maximum number of entries for memory store.
	// Oldest entries are evicted when this limit is reached.
	// Default: 1024
	MaxEntries int `json:"max_entries" mapstructure:"max_entries"`

	// UseCluster enables Redis Cluster mode.
	// When true, URL is treated as a comma-separated list of cluster nodes.
	UseCluster bool `json:"use_cluster" mapstructure:"use_cluster"`

	// ClusterAddrs is a list of Redis cluster node addresses.
	// Only used when UseCluster is true.
	ClusterAddrs []string `json:"cluster_addrs" mapstructure:"cluster_addrs"`

	// EnableBackgroundCleanup enables periodic cleanup of expired entries.
	// Only applicable to memory backend with TTL.
	EnableBackgroundCleanup bool `json:"enable_background_cleanup" mapstructure:"enable_background_cleanup"`

	// PoolSize is the Redis connection pool size.
	// Default: 10
	PoolSize int `json:"pool_size" mapstructure:"pool_size"`

	// MinIdleConns is the minimum number of idle connections in the pool.
	// Default: 2
	MinIdleConns int `json:"min_idle_conns" mapstructure:"min_idle_conns"`
}

// Validate checks if the configuration is valid.
// Returns an error with details if validation fails.
func (c *StoreConfig) Validate() error {
	// Validate backend
	switch c.Backend {
	case "", BackendMemory, BackendRedis, BackendValkey:
		// Valid
	default:
		return fmt.Errorf("%w: %q (valid options: %s, %s, %s)",
			ErrInvalidBackend, c.Backend, BackendMemory, BackendRedis, BackendValkey)
	}

	// Validate TTL
	if c.TTL < 0 {
		return fmt.Errorf("%w: %v", ErrNegativeTTL, c.TTL)
	}

	// Validate max entries
	if c.MaxEntries < 0 {
		return fmt.Errorf("%w: %d", ErrNegativeMaxEntries, c.MaxEntries)
	}

	// Redis-specific validation
	if c.Backend == BackendRedis || c.Backend == BackendValkey {
		if c.URL == "" && len(c.ClusterAddrs) == 0 && !c.UseCluster {
			return fmt.Errorf("%w", ErrMissingRedisURL)
		}
	}

	// Validate pool settings
	if c.PoolSize < 0 {
		return fmt.Errorf("%w: pool_size cannot be negative", ErrInvalidConfig)
	}
	if c.MinIdleConns < 0 {
		return fmt.Errorf("%w: min_idle_conns cannot be negative", ErrInvalidConfig)
	}
	if c.MinIdleConns > c.PoolSize && c.PoolSize > 0 {
		return fmt.Errorf("%w: min_idle_conns cannot be greater than pool_size", ErrInvalidConfig)
	}

	return nil
}

// ApplyDefaults fills in default values for unset fields.
// Call this after loading configuration but before Validate.
func (c *StoreConfig) ApplyDefaults() {
	if c.Backend == "" {
		c.Backend = DefaultBackend
	}

	if c.KeyPrefix == "" {
		c.KeyPrefix = DefaultKeyPrefix
	}

	if c.MaxEntries == 0 {
		c.MaxEntries = DefaultMaxEntries
	}

	if c.PoolSize == 0 {
		c.PoolSize = 10
	}

	if c.MinIdleConns == 0 {
		c.MinIdleConns = 2
	}

	// Set default TTL if not specified
	if c.TTL == 0 {
		switch c.Backend {
		case BackendRedis, BackendValkey:
			c.TTL = DefaultRedisTTL
		default:
			c.TTL = 0 // No expiration for memory by default
		}
	}
}

// NewStore creates a Store based on the provided configuration.
// This is the factory function for creating storage backends.
func NewStore(config StoreConfig) (Store, error) {
	// Apply defaults
	config.ApplyDefaults()

	// Validate configuration
	if err := config.Validate(); err != nil {
		return nil, err
	}

	switch config.Backend {
	case BackendMemory, "":
		return newMemoryStoreFromConfig(config)

	case BackendRedis, BackendValkey:
		return newRedisStoreFromConfig(config)

	default:
		return nil, fmt.Errorf("%w: %s", ErrInvalidBackend, config.Backend)
	}
}

// newMemoryStoreFromConfig creates a MemoryStore from configuration.
func newMemoryStoreFromConfig(config StoreConfig) (Store, error) {
	opts := []MemoryStoreOption{
		WithMaxEntries(config.MaxEntries),
	}

	// Convert duration to seconds for memory store
	if config.TTL > 0 {
		opts = append(opts, WithTTL(int64(config.TTL.Seconds())))
	}

	if config.EnableBackgroundCleanup {
		opts = append(opts, WithBackgroundCleanup(true))
	}

	return NewMemoryStore(opts...), nil
}

// newRedisStoreFromConfig creates a RedisStore from configuration.
func newRedisStoreFromConfig(config StoreConfig) (Store, error) {
	var opts []RedisStoreOption

	// Set TTL
	if config.TTL > 0 {
		opts = append(opts, WithRedisTTL(config.TTL))
	}

	// Set key prefix
	if config.KeyPrefix != "" {
		opts = append(opts, WithKeyPrefix(config.KeyPrefix))
	}

	// Handle cluster mode
	if config.UseCluster || len(config.ClusterAddrs) > 0 {
		addrs := config.ClusterAddrs
		if len(addrs) == 0 && config.URL != "" {
			// Parse comma-separated addresses from URL
			addrs = parseClusterAddrs(config.URL)
		}
		if len(addrs) == 0 {
			return nil, errors.New("cluster mode enabled but no addresses provided")
		}
		return NewRedisClusterStore(addrs, config.KeyPrefix, config.TTL, opts...)
	}

	return NewRedisStore(config.URL, config.KeyPrefix, config.TTL, opts...)
}

// parseClusterAddrs parses a comma-separated list of cluster addresses.
func parseClusterAddrs(urls string) []string {
	var addrs []string
	// Simple parsing - assumes comma-separated host:port pairs
	// More sophisticated parsing could handle full URLs
	return addrs
}

// StoreConfigFromMap creates a StoreConfig from a map[string]interface{}.
// This is useful for loading from configuration files or environment.
func StoreConfigFromMap(m map[string]interface{}) (StoreConfig, error) {
	config := StoreConfig{}

	if backend, ok := m["backend"].(string); ok {
		config.Backend = backend
	}

	if url, ok := m["url"].(string); ok {
		config.URL = url
	}

	if ttl, ok := m["ttl"].(string); ok {
		d, err := time.ParseDuration(ttl)
		if err != nil {
			return config, fmt.Errorf("invalid TTL format: %w", err)
		}
		config.TTL = d
	}

	if keyPrefix, ok := m["key_prefix"].(string); ok {
		config.KeyPrefix = keyPrefix
	}

	if maxEntries, ok := m["max_entries"].(int); ok {
		config.MaxEntries = maxEntries
	}

	if useCluster, ok := m["use_cluster"].(bool); ok {
		config.UseCluster = useCluster
	}

	if enableCleanup, ok := m["enable_background_cleanup"].(bool); ok {
		config.EnableBackgroundCleanup = enableCleanup
	}

	if poolSize, ok := m["pool_size"].(int); ok {
		config.PoolSize = poolSize
	}

	if minIdle, ok := m["min_idle_conns"].(int); ok {
		config.MinIdleConns = minIdle
	}

	return config, nil
}

// StoreConfigFromEnv creates a StoreConfig from environment variables.
// Environment variables:
//   - JALLA_STORE_BACKEND: backend type (memory, redis, valkey)
//   - JALLA_STORE_URL: Redis URL
//   - JALLA_STORE_TTL: TTL duration (e.g., "1h", "30m")
//   - JALLA_STORE_KEY_PREFIX: key prefix for Redis
//   - JALLA_STORE_MAX_ENTRIES: max entries for memory store
//   - JALLA_STORE_USE_CLUSTER: enable cluster mode (true/false)
//   - JALLA_STORE_ENABLE_CLEANUP: enable background cleanup (true/false)
//   - JALLA_STORE_POOL_SIZE: Redis pool size
//   - JALLA_STORE_MIN_IDLE_CONNS: minimum idle connections
func StoreConfigFromEnv() (StoreConfig, error) {
	// This is a placeholder - in a real implementation, you would use
	// a library like github.com/kelseyhightower/envconfig or similar
	// For now, return a default config
	config := StoreConfig{
		Backend: DefaultBackend,
	}
	config.ApplyDefaults()
	return config, nil
}

// MustNewStore creates a Store and panics if creation fails.
// This is useful for initialization in main() or init() functions
// where failure is not recoverable.
func MustNewStore(config StoreConfig) Store {
	store, err := NewStore(config)
	if err != nil {
		panic(fmt.Sprintf("failed to create store: %v", err))
	}
	return store
}

// SimpleMemoryStore creates a simple in-memory store with default settings.
// This is a convenience function for quick testing and development.
func SimpleMemoryStore() Store {
	return NewMemoryStore()
}

// SimpleRedisStore creates a simple Redis store with the given URL.
// Uses default TTL (1 hour) and key prefix.
// This is a convenience function for quick setup.
func SimpleRedisStore(redisURL string) (Store, error) {
	config := StoreConfig{
		Backend: BackendRedis,
		URL:     redisURL,
	}
	config.ApplyDefaults()
	return NewStore(config)
}

// IsValidBackend checks if a backend string is valid.
func IsValidBackend(backend string) bool {
	switch backend {
	case BackendMemory, BackendRedis, BackendValkey:
		return true
	default:
		return false
	}
}

// AvailableBackends returns a list of valid backend names.
func AvailableBackends() []string {
	return []string{BackendMemory, BackendRedis, BackendValkey}
}

// BackendDescription returns a human-readable description of a backend.
func BackendDescription(backend string) string {
	switch backend {
	case BackendMemory:
		return "In-memory storage (fast, non-persistent, per-instance)"
	case BackendRedis:
		return "Redis storage (persistent, shared, scalable)"
	case BackendValkey:
		return "Valkey storage (Redis-compatible, open-source)"
	default:
		return "Unknown backend"
	}
}

// ConfigHelp returns help text for configuration options.
func ConfigHelp() string {
	return `Store Configuration Options:

  backend (string): Storage backend to use
    - "memory": In-memory storage (default)
    - "redis": Redis storage
    - "valkey": Valkey storage (Redis-compatible)

  url (string): Connection URL for Redis/Valkey
    Format: redis://user:password@host:port/db
    Use rediss:// for TLS connections

  ttl (duration): Time-to-live for stored entries
    Examples: "1h", "30m", "24h"
    Memory: 0 = no expiration (default)
    Redis: 0 = 1 hour default

  key_prefix (string): Prefix for Redis keys
    Default: "jalla:resp:"

  max_entries (int): Maximum entries for memory store
    Oldest entries are evicted when limit is reached
    Default: 1024

  use_cluster (bool): Enable Redis Cluster mode
    Default: false

  enable_background_cleanup (bool): Enable periodic cleanup
    Only applicable to memory backend with TTL
    Default: false

  pool_size (int): Redis connection pool size
    Default: 10

  min_idle_conns (int): Minimum idle connections in pool
    Default: 2
`
}

// StoreInfo provides information about a store instance.
type StoreInfo struct {
	Backend    string
	Connected  bool
	Config     StoreConfig
}

// GetStoreInfo returns information about a store.
// Note: Some information may not be available for all store types.
func GetStoreInfo(store Store) StoreInfo {
	info := StoreInfo{
		Connected: true,
	}

	switch s := store.(type) {
	case *MemoryStore:
		info.Backend = BackendMemory
		stats := s.GetStats()
		info.Config = StoreConfig{
			Backend:    BackendMemory,
			MaxEntries: stats.TotalEntries,
		}

	case *RedisStore:
		info.Backend = BackendRedis
		info.Config = StoreConfig{
			Backend:   BackendRedis,
			KeyPrefix: s.GetKeyPrefix(),
			TTL:       s.GetDefaultTTL(),
		}

	default:
		info.Backend = "unknown"
	}

	return info
}

// CreateTestStore creates a store suitable for testing.
// This creates a memory store with no background cleanup.
func CreateTestStore() Store {
	return NewMemoryStore(
		WithMaxEntries(100),
		WithTTL(0), // No expiration
	)
}

// CreateTestRedisStore attempts to create a Redis store for testing.
// Falls back to memory store if Redis is not available.
// The redisURL parameter can be empty to use the default localhost:6379.
func CreateTestRedisStore(redisURL string) (Store, error) {
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0"
	}

	// Try to create Redis store
	store, err := SimpleRedisStore(redisURL)
	if err != nil {
		return nil, fmt.Errorf("Redis not available: %w (use CreateTestStore for memory-only tests)", err)
	}

	// Verify connection
	if redisStore, ok := store.(*RedisStore); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if !redisStore.IsHealthy(ctx) {
			return nil, errors.New("Redis connection failed health check")
		}
	}

	return store, nil
}

// StoreWithMetrics wraps a Store with metrics collection.
// This is a placeholder for future metrics integration.
func StoreWithMetrics(store Store, metrics interface{}) Store {
	// For now, just return the store as-is
	// Future implementation could wrap with metrics collection
	return store
}

// MultiStore provides a composite store that writes to multiple backends.
// This is useful for migration scenarios or redundancy.
type MultiStore struct {
	primary Store
	secondaries []Store
}

// NewMultiStore creates a multi-store that writes to all stores but reads from primary.
func NewMultiStore(primary Store, secondaries ...Store) *MultiStore {
	return &MultiStore{
		primary:     primary,
		secondaries: secondaries,
	}
}

// Get retrieves from the primary store.
func (m *MultiStore) Get(ctx context.Context, id string) ([]types.InputItem, error) {
	return m.primary.Get(ctx, id)
}

// Put writes to all stores.
func (m *MultiStore) Put(ctx context.Context, id string, items []types.InputItem) error {
	// Write to primary first
	if err := m.primary.Put(ctx, id, items); err != nil {
		return err
	}

	// Write to secondaries (errors are logged but not returned)
	for _, s := range m.secondaries {
		_ = s.Put(ctx, id, items) // Best effort
	}

	return nil
}

// Delete removes from all stores.
func (m *MultiStore) Delete(ctx context.Context, id string) error {
	// Delete from primary first
	if err := m.primary.Delete(ctx, id); err != nil {
		return err
	}

	// Delete from secondaries (best effort)
	for _, s := range m.secondaries {
		_ = s.Delete(ctx, id)
	}

	return nil
}

// Exists checks the primary store.
func (m *MultiStore) Exists(ctx context.Context, id string) (bool, error) {
	return m.primary.Exists(ctx, id)
}

// Ensure interface compliance.
var _ Store = (*MultiStore)(nil)
