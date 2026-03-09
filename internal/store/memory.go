package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/pandelisz/jalla/internal/types"
)

const (
	// DefaultMemoryMaxEntries is the default maximum number of entries in the memory store.
	DefaultMemoryMaxEntries = 1024

	// DefaultMemoryTTL is the default TTL for memory store entries (0 = no expiration).
	// Note: TTL support in MemoryStore is optional and disabled by default.
	DefaultMemoryTTL = 0

	// CleanupInterval is how often to run background cleanup for expired entries.
	CleanupInterval = 5 * time.Minute

	// MinimumTTL is the minimum allowed TTL in seconds.
	MinimumTTL = 60 // 1 minute

	// MaximumTTL is the maximum allowed TTL in seconds.
	MaximumTTL = 30 * 24 * 60 * 60 // 30 days
)

var (
	// ErrMemoryStoreClosed is returned when operations are attempted on a closed store.
	ErrMemoryStoreClosed = errors.New("memory store is closed")

	// ErrMaxEntriesReached is returned when the store is at capacity and cannot evict.
	ErrMaxEntriesReached = errors.New("max entries reached and cannot evict")

	// ErrInvalidTTL is returned when an invalid TTL is provided.
	ErrInvalidTTL = errors.New("invalid TTL value")
)

// evictionPolicy defines how entries are evicted when the store is full.
type evictionPolicy int

const (
	// EvictLRU evicts the least recently used entry.
	EvictLRU evictionPolicy = iota
	// EvictOldest evicts the oldest entry by insertion time.
	EvictOldest
	// EvictRandom evicts a random entry.
	EvictRandom
	// NoEviction returns an error when the store is full.
	NoEviction
)

// memoryStoreEntry wraps a timeline with metadata for LRU tracking and expiration.
type memoryStoreEntry struct {
	timeline    Timeline
	accessedAt  int64 // Unix nanoseconds for precise LRU ordering
	insertedAt  int64 // Unix nanoseconds
	expiresAt   int64 // Unix seconds, 0 means no expiration
	accessCount int64 // Number of times accessed
}

// isExpired checks if the entry has expired.
func (e *memoryStoreEntry) isExpired(now int64) bool {
	if e.expiresAt == 0 {
		return false
	}
	return now >= e.expiresAt
}

// MemoryStore provides a thread-safe in-memory implementation of the Store interface.
// It supports optional TTL-based expiration and configurable size limits with LRU eviction.
type MemoryStore struct {
	mu       sync.RWMutex
	data     map[string]*memoryStoreEntry
	maxEntries   int
	ttlSeconds   int64
	policy       evictionPolicy
	closed       bool
	lastAccessID string // tracks LRU order
	
	// Background cleanup
	cleanupTicker *time.Ticker
	stopCleanup   chan struct{}
	cleanupWg     sync.WaitGroup
}

// MemoryStoreOption configures a MemoryStore.
type MemoryStoreOption func(*MemoryStore)

// WithMaxEntries sets the maximum number of entries before eviction.
func WithMaxEntries(max int) MemoryStoreOption {
	return func(s *MemoryStore) {
		if max > 0 {
			s.maxEntries = max
		}
	}
}

// WithTTL enables TTL-based expiration for entries (in seconds).
// Set to 0 or negative to disable expiration.
func WithTTL(seconds int64) MemoryStoreOption {
	return func(s *MemoryStore) {
		s.ttlSeconds = seconds
	}
}

// WithEvictionPolicy sets the eviction policy when the store is full.
func WithEvictionPolicy(policy evictionPolicy) MemoryStoreOption {
	return func(s *MemoryStore) {
		s.policy = policy
	}
}

// WithBackgroundCleanup enables periodic background cleanup of expired entries.
func WithBackgroundCleanup(enabled bool) MemoryStoreOption {
	return func(s *MemoryStore) {
		if enabled && s.cleanupTicker == nil {
			s.startCleanup()
		}
	}
}

// NewMemoryStore creates a new in-memory store with the given options.
// By default, it uses LRU eviction and a max of 1024 entries.
func NewMemoryStore(opts ...MemoryStoreOption) *MemoryStore {
	s := &MemoryStore{
		data:       make(map[string]*memoryStoreEntry),
		maxEntries: DefaultMemoryMaxEntries,
		ttlSeconds: DefaultMemoryTTL,
		policy:     EvictLRU,
		stopCleanup: make(chan struct{}),
	}

	// Apply options
	for _, opt := range opts {
		opt(s)
	}

	return s
}

// NewMemoryStoreWithTTL creates a memory store with TTL-based expiration.
// This is a convenience constructor for the common case of wanting TTL.
func NewMemoryStoreWithTTL(ttlSeconds int64) *MemoryStore {
	return NewMemoryStore(
		WithTTL(ttlSeconds),
		WithBackgroundCleanup(true),
	)
}

// startCleanup starts the background cleanup goroutine.
func (s *MemoryStore) startCleanup() {
	s.cleanupTicker = time.NewTicker(CleanupInterval)
	s.cleanupWg.Add(1)
	go s.cleanupLoop()
}

// cleanupLoop runs periodically to remove expired entries.
func (s *MemoryStore) cleanupLoop() {
	defer s.cleanupWg.Done()
	for {
		select {
		case <-s.cleanupTicker.C:
			s.CleanupExpired()
		case <-s.stopCleanup:
			return
		}
	}
}

// StopCleanup stops the background cleanup goroutine.
// This should be called before discarding the store to avoid goroutine leaks.
func (s *MemoryStore) StopCleanup() {
	s.mu.Lock()
	if s.cleanupTicker != nil {
		s.cleanupTicker.Stop()
		close(s.stopCleanup)
		s.cleanupTicker = nil
	}
	s.mu.Unlock()
	s.cleanupWg.Wait()
}

// Close closes the store and stops background cleanup.
// After Close is called, all operations will return ErrMemoryStoreClosed.
func (s *MemoryStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}

	s.closed = true
	if s.cleanupTicker != nil {
		s.cleanupTicker.Stop()
		close(s.stopCleanup)
	}

	// Clear all data
	s.data = make(map[string]*memoryStoreEntry)

	return nil
}

// Get retrieves a response timeline by ID.
// Returns ErrNotFound if the timeline does not exist or has expired.
func (s *MemoryStore) Get(ctx context.Context, id string) ([]types.InputItem, error) {
	if err := s.checkClosed(); err != nil {
		return nil, err
	}

	if err := ValidateID(id); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.data[id]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}

	// Check if expired
	if entry.isExpired(time.Now().Unix()) {
		return nil, fmt.Errorf("%w: %s (expired)", ErrNotFound, id)
	}

	// Update access tracking
	entry.accessedAt = time.Now().UnixNano()
	entry.accessCount++
	s.lastAccessID = id

	// Return a clone to prevent external modification
	return CloneTimeline(entry.timeline), nil
}

// Put stores a response timeline by ID.
// Overwrites any existing entry with the same ID.
// If the store is at capacity, applies the configured eviction policy.
func (s *MemoryStore) Put(ctx context.Context, id string, items []types.InputItem) error {
	if err := s.checkClosed(); err != nil {
		return err
	}

	if err := ValidateID(id); err != nil {
		return err
	}

	if err := ValidateTimeline(items); err != nil {
		return fmt.Errorf("%w: %v", ErrStorageFailed, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Evict if at capacity and this is a new entry
	if _, exists := s.data[id]; !exists && len(s.data) >= s.maxEntries {
		if err := s.evictEntry(); err != nil {
			return err
		}
	}

	now := time.Now()
	entry := &memoryStoreEntry{
		timeline:   CloneTimeline(items),
		accessedAt: now.UnixNano(),
		insertedAt: now.UnixNano(),
		accessCount: 0,
	}

	// Set expiration if TTL is enabled
	if s.ttlSeconds > 0 {
		entry.expiresAt = now.Unix() + s.ttlSeconds
	}

	s.data[id] = entry
	return nil
}

// Delete removes a stored response timeline.
// Returns nil if the timeline does not exist (idempotent).
func (s *MemoryStore) Delete(ctx context.Context, id string) error {
	if err := s.checkClosed(); err != nil {
		return err
	}

	if err := ValidateID(id); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.data, id)
	return nil
}

// Exists checks if a response timeline exists in the store.
// Returns false for expired entries.
func (s *MemoryStore) Exists(ctx context.Context, id string) (bool, error) {
	if err := s.checkClosed(); err != nil {
		return false, err
	}

	if err := ValidateID(id); err != nil {
		return false, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.data[id]
	if !exists {
		return false, nil
	}

	// Check if expired
	if entry.isExpired(time.Now().Unix()) {
		return false, nil
	}

	return true, nil
}

// checkClosed returns an error if the store is closed.
func (s *MemoryStore) checkClosed() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrMemoryStoreClosed
	}
	return nil
}

// evictEntry removes an entry according to the eviction policy.
// Must be called with write lock held.
func (s *MemoryStore) evictEntry() error {
	switch s.policy {
	case EvictLRU:
		return s.evictLRU()
	case EvictOldest:
		return s.evictOldest()
	case EvictRandom:
		return s.evictRandom()
	case NoEviction:
		return ErrMaxEntriesReached
	default:
		return s.evictLRU()
	}
}

// evictLRU removes the least recently used entry.
func (s *MemoryStore) evictLRU() error {
	var oldestID string
	var oldestTime int64 = 0

	for id, entry := range s.data {
		if oldestTime == 0 || entry.accessedAt < oldestTime {
			oldestTime = entry.accessedAt
			oldestID = id
		}
	}

	if oldestID != "" {
		delete(s.data, oldestID)
		return nil
	}

	return ErrMaxEntriesReached
}

// evictOldest removes the oldest entry by insertion time.
func (s *MemoryStore) evictOldest() error {
	var oldestID string
	var oldestTime int64 = 0

	for id, entry := range s.data {
		if oldestTime == 0 || entry.insertedAt < oldestTime {
			oldestTime = entry.insertedAt
			oldestID = id
		}
	}

	if oldestID != "" {
		delete(s.data, oldestID)
		return nil
	}

	return ErrMaxEntriesReached
}

// evictRandom removes a random entry.
func (s *MemoryStore) evictRandom() error {
	for id := range s.data {
		delete(s.data, id)
		return nil
	}
	return ErrMaxEntriesReached
}

// CleanupExpired removes all expired entries from the store.
// This is called automatically if background cleanup is enabled,
// or can be called manually for stores without background cleanup.
func (s *MemoryStore) CleanupExpired() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0
	}

	now := time.Now().Unix()
	var removed int

	for id, entry := range s.data {
		if entry.isExpired(now) {
			delete(s.data, id)
			removed++
		}
	}

	return removed
}

// Stats returns statistics about the memory store.
type MemoryStoreStats struct {
	TotalEntries    int
	ExpiredEntries  int
	TotalSize       int // Estimated size in bytes
	AvgAccessCount  float64
	OldestEntryAge  time.Duration
	NewestEntryAge  time.Duration
}

// GetStats returns statistics about the store's current state.
func (s *MemoryStore) GetStats() MemoryStoreStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	nowUnix := now.Unix()

	stats := MemoryStoreStats{
		TotalEntries: len(s.data),
	}

	if len(s.data) == 0 {
		return stats
	}

	var totalAccessCount int64
	var oldestInsert int64
	var newestInsert int64

	for _, entry := range s.data {
		if entry.isExpired(nowUnix) {
			stats.ExpiredEntries++
		}

		stats.TotalSize += EstimateTimelineSize(entry.timeline)
		totalAccessCount += entry.accessCount

		if oldestInsert == 0 || entry.insertedAt < oldestInsert {
			oldestInsert = entry.insertedAt
		}
		if newestInsert == 0 || entry.insertedAt > newestInsert {
			newestInsert = entry.insertedAt
		}
	}

	stats.AvgAccessCount = float64(totalAccessCount) / float64(len(s.data))
	stats.OldestEntryAge = now.Sub(time.Unix(0, oldestInsert))
	stats.NewestEntryAge = now.Sub(time.Unix(0, newestInsert))

	return stats
}

// Len returns the number of entries in the store (including expired).
func (s *MemoryStore) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data)
}

// IsFull returns true if the store has reached its maximum capacity.
func (s *MemoryStore) IsFull() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data) >= s.maxEntries
}

// SetMaxEntries updates the maximum number of entries allowed.
// If the current count exceeds the new max, entries are evicted.
func (s *MemoryStore) SetMaxEntries(max int) error {
	if max <= 0 {
		return errors.New("max entries must be positive")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.maxEntries = max

	// Evict entries if over the new limit
	for len(s.data) > s.maxEntries {
		if err := s.evictEntry(); err != nil {
			return err
		}
	}

	return nil
}

// SetTTL updates the TTL for new entries (doesn't affect existing entries).
func (s *MemoryStore) SetTTL(seconds int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ttlSeconds = seconds
}

// Clear removes all entries from the store.
func (s *MemoryStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = make(map[string]*memoryStoreEntry)
}

// Keys returns all keys currently in the store (including expired).
func (s *MemoryStore) Keys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	keys := make([]string, 0, len(s.data))
	for id := range s.data {
		keys = append(keys, id)
	}
	return keys
}

// GetEntryAge returns how long an entry has been in the store.
// Returns an error if the entry doesn't exist.
func (s *MemoryStore) GetEntryAge(id string) (time.Duration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.data[id]
	if !exists {
		return 0, ErrNotFound
	}

	return time.Since(time.Unix(0, entry.insertedAt)), nil
}

// GetEntryAccessCount returns how many times an entry has been accessed.
// Returns an error if the entry doesn't exist.
func (s *MemoryStore) GetEntryAccessCount(id string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, exists := s.data[id]
	if !exists {
		return 0, ErrNotFound
	}

	return entry.accessCount, nil
}

// MemoryStoreSnapshot provides a snapshot of the store's contents.
// This is useful for debugging and testing.
type MemoryStoreSnapshot struct {
	Entries map[string]MemoryStoreEntrySnapshot
	Config  MemoryStoreConfig
}

// MemoryStoreEntrySnapshot represents a single entry in a snapshot.
type MemoryStoreEntrySnapshot struct {
	ItemCount   int
	AccessCount int64
	Age         time.Duration
	Expired     bool
}

// MemoryStoreConfig represents the store's configuration.
type MemoryStoreConfig struct {
	MaxEntries   int
	TTLSeconds   int64
	EvictionPolicy string
}

// Snapshot creates a snapshot of the store's current state.
func (s *MemoryStore) Snapshot() MemoryStoreSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now().Unix()
	entries := make(map[string]MemoryStoreEntrySnapshot, len(s.data))

	for id, entry := range s.data {
		entries[id] = MemoryStoreEntrySnapshot{
			ItemCount:   len(entry.timeline),
			AccessCount: entry.accessCount,
			Age:         time.Since(time.Unix(0, entry.insertedAt)),
			Expired:     entry.isExpired(now),
		}
	}

	policyName := "LRU"
	switch s.policy {
	case EvictOldest:
		policyName = "Oldest"
	case EvictRandom:
		policyName = "Random"
	case NoEviction:
		policyName = "None"
	}

	return MemoryStoreSnapshot{
		Entries: entries,
		Config: MemoryStoreConfig{
			MaxEntries:     s.maxEntries,
			TTLSeconds:     s.ttlSeconds,
			EvictionPolicy: policyName,
		},
	}
}

// ValidateTTL checks if a TTL value is within acceptable bounds.
func ValidateTTL(ttlSeconds int64) error {
	if ttlSeconds < 0 {
		return fmt.Errorf("%w: TTL cannot be negative", ErrInvalidTTL)
	}
	if ttlSeconds > 0 && ttlSeconds < MinimumTTL {
		return fmt.Errorf("%w: TTL must be at least %d seconds", ErrInvalidTTL, MinimumTTL)
	}
	if ttlSeconds > MaximumTTL {
		return fmt.Errorf("%w: TTL cannot exceed %d seconds", ErrInvalidTTL, MaximumTTL)
	}
	return nil
}

// SanitizeAndValidateTimeline validates and sanitizes a timeline before storage.
func SanitizeAndValidateTimeline(items []types.InputItem) ([]types.InputItem, error) {
	if err := ValidateTimeline(items); err != nil {
		return nil, err
	}
	return SanitizeTimelineForStorage(items), nil
}
