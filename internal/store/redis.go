package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/pandelisz/jalla/internal/types"
	"github.com/redis/go-redis/v9"
)

const (
	// DefaultRedisKeyPrefix is the default key prefix for Redis storage.
	DefaultRedisKeyPrefix = "jalla:resp:"

	// DefaultRedisTTL is the default TTL for Redis entries (1 hour).
	DefaultRedisTTL = 1 * time.Hour

	// MinimumRedisTTL is the minimum allowed TTL.
	MinimumRedisTTL = 1 * time.Minute

	// MaximumRedisTTL is the maximum allowed TTL (30 days).
	MaximumRedisTTL = 30 * 24 * time.Hour

	// DefaultDialTimeout is the timeout for establishing Redis connections.
	DefaultDialTimeout = 5 * time.Second

	// DefaultReadTimeout is the timeout for Redis read operations.
	DefaultReadTimeout = 3 * time.Second

	// DefaultWriteTimeout is the timeout for Redis write operations.
	DefaultWriteTimeout = 3 * time.Second

	// DefaultPoolSize is the default connection pool size.
	DefaultPoolSize = 10

	// DefaultMinIdleConns is the default minimum idle connections in the pool.
	DefaultMinIdleConns = 2
)

var (
	// ErrRedisNotConnected is returned when the Redis client is not connected.
	ErrRedisNotConnected = errors.New("redis client not connected")

	// ErrRedisOperationFailed is returned when a Redis operation fails.
	ErrRedisOperationFailed = errors.New("redis operation failed")

	// ErrInvalidTTL is returned when an invalid TTL is provided.
	// (reusing the error from memory.go)

	// ErrNilResponse is returned when Redis returns a nil response unexpectedly.
	ErrNilResponse = errors.New("redis returned nil response")

	// ErrClusterNotSupported is returned when cluster operations fail.
	ErrClusterNotSupported = errors.New("cluster operation not supported")
)

// RedisClient is an interface that abstracts both redis.Client and redis.ClusterClient.
// This allows the store to work with either a single Redis instance or a cluster.
type RedisClient interface {
	Get(ctx context.Context, key string) *redis.StringCmd
	Set(ctx context.Context, key string, value interface{}, expiration time.Duration) *redis.StatusCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Exists(ctx context.Context, keys ...string) *redis.IntCmd
	Ping(ctx context.Context) *redis.StatusCmd
	Close() error
}

// RedisStore provides a Redis/Valkey-backed implementation of the Store interface.
// It supports both single Redis instances and Redis Cluster configurations.
type RedisStore struct {
	client     RedisClient
	ttl        time.Duration
	keyPrefix  string
	closed     bool
	isCluster  bool
}

// RedisStoreOption configures a RedisStore.
type RedisStoreOption func(*RedisStore) error

// WithTTL sets a custom TTL for Redis entries.
func WithRedisTTL(ttl time.Duration) RedisStoreOption {
	return func(s *RedisStore) error {
		if err := validateTTL(ttl); err != nil {
			return err
		}
		s.ttl = ttl
		return nil
	}
}

// WithKeyPrefix sets a custom key prefix.
func WithKeyPrefix(prefix string) RedisStoreOption {
	return func(s *RedisStore) error {
		if prefix == "" {
			return errors.New("key prefix cannot be empty")
		}
		s.keyPrefix = prefix
		return nil
	}
}

// WithExistingClient uses an existing Redis client instead of creating a new one.
// This is useful when you want to share a connection pool across multiple stores.
func WithExistingClient(client RedisClient) RedisStoreOption {
	return func(s *RedisStore) error {
		if client == nil {
			return errors.New("client cannot be nil")
		}
		s.client = client
		return nil
	}
}

// validateTTL checks if a TTL is within acceptable bounds.
func validateTTL(ttl time.Duration) error {
	if ttl < 0 {
		return errors.New("TTL cannot be negative")
	}
	if ttl > 0 && ttl < MinimumRedisTTL {
		return fmt.Errorf("TTL must be at least %v", MinimumRedisTTL)
	}
	if ttl > MaximumRedisTTL {
		return fmt.Errorf("TTL cannot exceed %v", MaximumRedisTTL)
	}
	return nil
}

// NewRedisStore creates a new Redis-backed store with the given URL and options.
// The URL should be in the format: redis://user:password@host:port/db
// For TLS connections, use rediss:// instead of redis://
func NewRedisStore(redisURL, keyPrefix string, ttl time.Duration, opts ...RedisStoreOption) (*RedisStore, error) {
	if err := validateTTL(ttl); err != nil {
		return nil, fmt.Errorf("invalid TTL: %w", err)
	}

	if keyPrefix == "" {
		keyPrefix = DefaultRedisKeyPrefix
	}

	store := &RedisStore{
		ttl:       ttl,
		keyPrefix: keyPrefix,
	}

	// Apply options first (they may set a custom client)
	for _, opt := range opts {
		if err := opt(store); err != nil {
			return nil, err
		}
	}

	// Create client if not provided via option
	if store.client == nil {
		if redisURL == "" {
			return nil, errors.New("redis URL is required when not using WithExistingClient")
		}

		opt, err := redis.ParseURL(redisURL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse Redis URL: %w", err)
		}

		// Set reasonable defaults for connection pooling
		if opt.PoolSize == 0 {
			opt.PoolSize = DefaultPoolSize
		}
		if opt.MinIdleConns == 0 {
			opt.MinIdleConns = DefaultMinIdleConns
		}
		if opt.DialTimeout == 0 {
			opt.DialTimeout = DefaultDialTimeout
		}
		if opt.ReadTimeout == 0 {
			opt.ReadTimeout = DefaultReadTimeout
		}
		if opt.WriteTimeout == 0 {
			opt.WriteTimeout = DefaultWriteTimeout
		}

		client := redis.NewClient(opt)
		store.client = client
	}

	// Verify connection
	ctx, cancel := context.WithTimeout(context.Background(), DefaultDialTimeout)
	defer cancel()

	if err := store.client.Ping(ctx).Err(); err != nil {
		store.client.Close()
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return store, nil
}

// NewRedisClusterStore creates a new Redis Cluster-backed store.
// The addrs parameter should be a list of cluster node addresses.
func NewRedisClusterStore(addrs []string, keyPrefix string, ttl time.Duration, opts ...RedisStoreOption) (*RedisStore, error) {
	if len(addrs) == 0 {
		return nil, errors.New("at least one cluster address is required")
	}

	if err := validateTTL(ttl); err != nil {
		return nil, fmt.Errorf("invalid TTL: %w", err)
	}

	if keyPrefix == "" {
		keyPrefix = DefaultRedisKeyPrefix
	}

	clusterOpts := &redis.ClusterOptions{
		Addrs:        addrs,
		PoolSize:     DefaultPoolSize,
		MinIdleConns: DefaultMinIdleConns,
		DialTimeout:  DefaultDialTimeout,
		ReadTimeout:  DefaultReadTimeout,
		WriteTimeout: DefaultWriteTimeout,
	}

	clusterClient := redis.NewClusterClient(clusterOpts)

	store := &RedisStore{
		client:    clusterClient,
		ttl:       ttl,
		keyPrefix: keyPrefix,
		isCluster: true,
	}

	// Apply custom options
	for _, opt := range opts {
		if err := opt(store); err != nil {
			clusterClient.Close()
			return nil, err
		}
	}

	// Verify connection
	ctx, cancel := context.WithTimeout(context.Background(), DefaultDialTimeout)
	defer cancel()

	if err := clusterClient.Ping(ctx).Err(); err != nil {
		clusterClient.Close()
		return nil, fmt.Errorf("failed to connect to Redis cluster: %w", err)
	}

	return store, nil
}

// Close closes the Redis client connection.
// After Close is called, all operations will return ErrRedisNotConnected.
func (s *RedisStore) Close() error {
	if s.closed {
		return nil
	}

	s.closed = true
	return s.client.Close()
}

// key generates the full Redis key for a response ID.
func (s *RedisStore) key(id string) string {
	return s.keyPrefix + id
}

// Get retrieves a response timeline by ID.
// Returns ErrNotFound if the timeline does not exist.
func (s *RedisStore) Get(ctx context.Context, id string) ([]types.InputItem, error) {
	if s.closed {
		return nil, ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return nil, err
	}

	key := s.key(id)

	cmd := s.client.Get(ctx, key)
	if err := cmd.Err(); err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	data, err := cmd.Result()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	var items []types.InputItem
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSerializationFailed, err)
	}

	return items, nil
}

// Put stores a response timeline by ID.
// Overwrites any existing entry with the same ID.
func (s *RedisStore) Put(ctx context.Context, id string, items []types.InputItem) error {
	if s.closed {
		return ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return err
	}

	if err := ValidateTimeline(items); err != nil {
		return fmt.Errorf("%w: %v", ErrStorageFailed, err)
	}

	// Sanitize before storage
	sanitized := SanitizeTimelineForStorage(items)

	data, err := json.Marshal(sanitized)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSerializationFailed, err)
	}

	key := s.key(id)

	if err := s.client.Set(ctx, key, data, s.ttl).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	return nil
}

// Delete removes a stored response timeline.
// Returns nil if the timeline does not exist (idempotent).
func (s *RedisStore) Delete(ctx context.Context, id string) error {
	if s.closed {
		return ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return err
	}

	key := s.key(id)

	// Redis DEL is idempotent - it returns 0 if the key doesn't exist
	err := s.client.Del(ctx, key).Err()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	return nil
}

// Exists checks if a response timeline exists in the store.
func (s *RedisStore) Exists(ctx context.Context, id string) (bool, error) {
	if s.closed {
		return false, ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return false, err
	}

	key := s.key(id)

	cmd := s.client.Exists(ctx, key)
	if err := cmd.Err(); err != nil {
		return false, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	count, err := cmd.Result()
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
	}

	return count > 0, nil
}

// SetTTL updates the TTL for a specific entry.
// This extends or reduces the remaining lifetime of an existing entry.
func (s *RedisStore) SetTTL(ctx context.Context, id string, ttl time.Duration) error {
	if s.closed {
		return ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return err
	}

	if err := validateTTL(ttl); err != nil {
		return err
	}

	key := s.key(id)

	// Check if key exists first
	exists, err := s.Exists(ctx, id)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}

	// Use EXPIRE command to set new TTL
	// For redis.Client
	if client, ok := s.client.(*redis.Client); ok {
		if err := client.Expire(ctx, key, ttl).Err(); err != nil {
			return fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return nil
	}

	// For redis.ClusterClient
	if clusterClient, ok := s.client.(*redis.ClusterClient); ok {
		if err := clusterClient.Expire(ctx, key, ttl).Err(); err != nil {
			return fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return nil
	}

	return ErrClusterNotSupported
}

// GetTTL returns the remaining TTL for an entry.
// Returns -1 if the entry exists but has no TTL, -2 if the entry doesn't exist.
func (s *RedisStore) GetTTL(ctx context.Context, id string) (time.Duration, error) {
	if s.closed {
		return 0, ErrRedisNotConnected
	}

	if err := ValidateID(id); err != nil {
		return 0, err
	}

	key := s.key(id)

	// For redis.Client
	if client, ok := s.client.(*redis.Client); ok {
		ttl, err := client.TTL(ctx, key).Result()
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return ttl, nil
	}

	// For redis.ClusterClient
	if clusterClient, ok := s.client.(*redis.ClusterClient); ok {
		ttl, err := clusterClient.TTL(ctx, key).Result()
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return ttl, nil
	}

	return 0, ErrClusterNotSupported
}

// Ping checks the connection to Redis.
// Returns an error if the ping fails.
func (s *RedisStore) Ping(ctx context.Context) error {
	if s.closed {
		return ErrRedisNotConnected
	}

	return s.client.Ping(ctx).Err()
}

// Health returns a simple health check result.
func (s *RedisStore) Health(ctx context.Context) error {
	return s.Ping(ctx)
}

// Stats returns statistics about the Redis connection.
// Note: In Redis Cluster mode, these are per-node stats.
type RedisStats struct {
	IsCluster     bool
	KeyPrefix     string
	DefaultTTL    time.Duration
	PoolSize      int
	MinIdleConns  int
}

// GetStats returns statistics about the Redis connection.
func (s *RedisStore) GetStats() RedisStats {
	stats := RedisStats{
		IsCluster:  s.isCluster,
		KeyPrefix:  s.keyPrefix,
		DefaultTTL: s.ttl,
	}

	// Try to get pool stats from underlying client
	if client, ok := s.client.(*redis.Client); ok {
		poolStats := client.PoolStats()
		stats.PoolSize = int(poolStats.TotalConns)
		stats.MinIdleConns = int(poolStats.IdleConns)
	}

	return stats
}

// ScanKeys scans for keys matching the store's key pattern.
// This is useful for administration and debugging.
// Note: This can be expensive on large Redis instances - use with caution.
func (s *RedisStore) ScanKeys(ctx context.Context, pattern string) ([]string, error) {
	if s.closed {
		return nil, ErrRedisNotConnected
	}

	fullPattern := s.keyPrefix + pattern
	var keys []string

	// For redis.Client
	if client, ok := s.client.(*redis.Client); ok {
		iter := client.Scan(ctx, 0, fullPattern, 0).Iterator()
		for iter.Next(ctx) {
			keys = append(keys, iter.Val())
		}
		if err := iter.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return keys, nil
	}

	// For redis.ClusterClient - need to scan across all nodes
	if clusterClient, ok := s.client.(*redis.ClusterClient); ok {
		// Get all nodes in the cluster
		nodes, err := clusterClient.ClusterNodes(ctx).Result()
		if err != nil {
			// Fallback: try scanning from a random node
			iter := clusterClient.Scan(ctx, 0, fullPattern, 0).Iterator()
			for iter.Next(ctx) {
				keys = append(keys, iter.Val())
			}
			if err := iter.Err(); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
			}
			return keys, nil
		}

		// Log nodes for debugging (in production, you might want to remove this)
		_ = nodes

		// Scan from a random node in the cluster
		iter := clusterClient.Scan(ctx, 0, fullPattern, 0).Iterator()
		for iter.Next(ctx) {
			keys = append(keys, iter.Val())
		}
		if err := iter.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		return keys, nil
	}

	return nil, ErrClusterNotSupported
}

// DeletePattern deletes all keys matching a pattern.
// Use with extreme caution - this can delete many keys!
func (s *RedisStore) DeletePattern(ctx context.Context, pattern string) (int64, error) {
	if s.closed {
		return 0, ErrRedisNotConnected
	}

	keys, err := s.ScanKeys(ctx, pattern)
	if err != nil {
		return 0, err
	}

	if len(keys) == 0 {
		return 0, nil
	}

	// Delete in batches to avoid blocking Redis
	const batchSize = 100
	var deleted int64

	for i := 0; i < len(keys); i += batchSize {
		end := i + batchSize
		if end > len(keys) {
			end = len(keys)
		}

		batch := keys[i:end]
		n, err := s.client.Del(ctx, batch...).Result()
		if err != nil {
			return deleted, fmt.Errorf("%w: %v", ErrRedisOperationFailed, err)
		}
		deleted += n
	}

	return deleted, nil
}

// KeyCount returns an estimate of the number of keys with the store's prefix.
// Note: This is an estimate and can be expensive on large instances.
func (s *RedisStore) KeyCount(ctx context.Context) (int64, error) {
	if s.closed {
		return 0, ErrRedisNotConnected
	}

	keys, err := s.ScanKeys(ctx, "*")
	if err != nil {
		return 0, err
	}

	return int64(len(keys)), nil
}

// RedisClient returns the underlying Redis client.
// This is useful for advanced operations not covered by the Store interface.
// Use with caution - modifying the client can affect store behavior.
func (s *RedisStore) RedisClient() RedisClient {
	return s.client
}

// IsCluster returns true if using Redis Cluster.
func (s *RedisStore) IsCluster() bool {
	return s.isCluster
}

// GetKeyPrefix returns the key prefix used by the store.
func (s *RedisStore) GetKeyPrefix() string {
	return s.keyPrefix
}

// GetDefaultTTL returns the default TTL used by the store.
func (s *RedisStore) GetDefaultTTL() time.Duration {
	return s.ttl
}

// IsHealthy performs a health check on the Redis connection.
// Returns true if the connection is healthy, false otherwise.
func (s *RedisStore) IsHealthy(ctx context.Context) bool {
	return s.Ping(ctx) == nil
}

// WaitForConnection attempts to connect to Redis with retries.
// Returns an error if the connection cannot be established within the timeout.
func WaitForConnection(ctx context.Context, redisURL string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return fmt.Errorf("failed to parse Redis URL: %w", err)
	}

	client := redis.NewClient(opt)
	defer client.Close()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		if err := client.Ping(ctx).Err(); err == nil {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for Redis connection: %w", ctx.Err())
		case <-ticker.C:
			// Retry
		}
	}
}

// IsRedisURL checks if a string looks like a Redis URL.
func IsRedisURL(url string) bool {
	return len(url) > 8 && (url[:8] == "redis://" || url[:9] == "rediss://")
}

// ExtractRedisOptions parses a Redis URL and returns the options.
// This is useful for inspecting connection settings without creating a client.
func ExtractRedisOptions(redisURL string) (*redis.Options, error) {
	return redis.ParseURL(redisURL)
}

// Ensure interface compliance at compile time.
var _ Store = (*RedisStore)(nil)
