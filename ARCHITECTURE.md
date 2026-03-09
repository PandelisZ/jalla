# Jalla Architecture

This document describes the technical architecture of the Jalla service, a unified LLM proxy that provides routing, failover, and storage capabilities across multiple AI providers (OpenAI, Anthropic, Gemini, and legacy OpenAI-compatible endpoints).

## Table of Contents

1. [System Overview](#system-overview)
2. [System Components](#system-components)
3. [Request Flow](#request-flow)
4. [Provider Interface](#provider-interface)
5. [Router with Failover](#router-with-failover)
6. [Store Abstraction](#store-abstraction)
7. [Type System](#type-system)

---

## System Overview

Jalla is a Go-based HTTP server that acts as a unified gateway for multiple LLM providers. It exposes an OpenAI-compatible Responses API while internally routing requests to configured providers based on model aliases, load balancing, and health status.

### Key Features

- **Multi-Provider Support**: OpenAI, Anthropic, Gemini, and legacy OpenAI-compatible APIs
- **Model Aliases**: Map simple names (e.g., "default", "fast") to actual provider models
- **Load Balancing**: Round-robin, random, and weighted strategies across healthy providers
- **Automatic Failover**: Fallback to alternative providers on errors with TTFT monitoring
- **Context Storage**: Optional storage of conversation history for `previous_response_id` support
- **Streaming & Non-Streaming**: Both SSE streaming and JSON response modes
- **Authentication**: Optional Firebase Auth middleware

---

## System Components

### Component Architecture

```
┌─────────────────────────────────────────────────────────────────────────┐
│                              HTTP Server                                  │
│                    (go-chi/chi router, middleware)                        │
│                                                                           │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────────┐   │
│  │   /health   │  │  /metrics   │  │ /responses  │  │ /v1/responses   │   │
│  └─────────────┘  └─────────────┘  └──────┬──────┘  └─────────────────┘   │
│                                           │                               │
│  ┌────────────────────────────────────────┘                               │
│  │                                                                        │
│  ▼                                                                        │
│  ┌───────────────────────────────────────────────────────────────────┐    │
│  │                    Authentication Layer (Optional)                   │    │
│  │                   Firebase Auth Middleware                           │    │
│  └───────────────────────────────────────────────────────────────────┘    │
│                                    │                                      │
│                                    ▼                                      │
│  ┌───────────────────────────────────────────────────────────────────┐    │
│  │                    CreateResponseHandler                             │    │
│  │  • Parse & validate request                                          │    │
│  │  • Hydrate context from store (if previous_response_id)              │    │
│  │  • Route to provider via Router                                      │    │
│  │  • Stream or return response                                         │    │
│  │  • Store result (if store=true)                                      │    │
│  └───────────────────────────────────────────────────────────────────┘    │
│                                    │                                      │
└────────────────────────────────────┼──────────────────────────────────────┘
                                     │
                                     ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                              Provider Router                              │
│                                                                           │
│  ┌──────────────────┐  ┌──────────────────┐  ┌─────────────────────┐     │
│  │  Model Aliases   │  │  Load Balancer   │  │   Health Checker    │     │
│  │                  │  │                  │  │                     │     │
│  │ "default" →      │  │ • round_robin    │  │ • Periodic checks   │     │
│  │   "gpt-4.1"      │  │ • random         │  │ • Mark unhealthy    │     │
│  │ "fast" →         │  │ • weighted       │  │ • Filter candidates  │    │
│  │   "claude-3-5"   │  │                  │  │                     │     │
│  └──────────────────┘  └──────────────────┘  └─────────────────────┘     │
│                                                                           │
│  ┌────────────────────────────────────────────────────────────────────┐  │
│  │                         FailoverProvider                            │  │
│  │  • Wraps primary provider with fallback chain                       │  │
│  │  • TTFT timeout monitoring for streaming                            │  │
│  │  • Exponential backoff between attempts                             │  │
│  └────────────────────────────────────────────────────────────────────┘  │
│                                    │                                      │
│         ┌────────────┬─────────────┼─────────────┬────────────┐           │
│         ▼            ▼             ▼             ▼            ▼           │
│  ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌──────────┐        │
│  │  OpenAI  │ │Anthropic │ │  Gemini  │ │ChatCompat│ │ Fallback │        │
│  │ Provider │ │ Provider │ │ Provider │ │ Provider │ │ Provider │        │
│  └──────────┘ └──────────┘ └──────────┘ └──────────┘ └──────────┘        │
│                                                                           │
└─────────────────────────────────────────────────────────────────────────┘
                                     │
                                     ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                              Store Abstraction                            │
│                                                                           │
│                    ┌─────────────────────────┐                            │
│                    │       Store Interface   │                            │
│                    │                         │                            │
│                    │  Get(ctx, id)           │                            │
│                    │  Put(ctx, id, items)    │                            │
│                    │  Delete(ctx, id)        │                            │
│                    │  Exists(ctx, id)        │                            │
│                    └─────────────┬───────────┘                            │
│                                  │                                        │
│                    ┌─────────────┴─────────────┐                         │
│                    ▼                             ▼                        │
│          ┌──────────────────────┐    ┌──────────────────────┐            │
│          │     MemoryStore      │    │     RedisStore       │            │
│          │                      │    │                      │            │
│          │ • In-memory map      │    │ • Redis/Valkey       │            │
│          │ • LRU eviction       │    │ • Distributed        │            │
│          │ • TTL support        │    │ • TTL support        │            │
│          │ • Thread-safe        │    │ • Connection pooling │            │
│          └──────────────────────┘    └──────────────────────┘            │
│                                                                           │
└─────────────────────────────────────────────────────────────────────────┘
```

### Component Descriptions

#### HTTP Server (`internal/server/`)

Built on [go-chi/chi](https://github.com/go-chi/chi), the server provides:

- **Middleware Stack**: Request ID logging, real IP extraction, recovery, CORS
- **Endpoints**:
  - `POST /responses` - Create a response (streaming or non-streaming)
  - `GET /responses` - WebSocket upgrade endpoint
  - `GET /health`, `/healthz` - Health checks
  - `GET /metrics` - Prometheus metrics (placeholder)
  - `POST /drain` - Graceful shutdown initiation

#### Authentication Layer (`internal/auth/`)

Optional Firebase Authentication middleware:
- Verifies Bearer tokens against Firebase Auth
- Skips auth for health/metrics endpoints
- Adds `X-Jalla-UID` header to authenticated requests
- Supports optional auth mode (passes through if no token and auth not required)

#### Provider Router (`internal/providers/router/`)

Central routing logic:
- **Model Resolution**: Maps aliases to target models and provider overrides
- **Load Balancing**: Selects from multiple capable providers
- **Health Checking**: Filters out unhealthy providers
- **Failover**: Wraps providers with automatic fallback chains

#### Providers (`internal/providers/`)

Provider implementations:
- **OpenAI**: Native OpenAI API client using official SDK
- **Anthropic**: Claude API integration
- **Gemini**: Google Gemini API integration
- **ChatCompat**: Legacy OpenAI chat completions compatibility layer

#### Store (`internal/store/`)

Conversation storage for `previous_response_id` support:
- **MemoryStore**: In-memory with LRU eviction and TTL
- **RedisStore**: Distributed Redis/Valkey backend
- **Timeline Operations**: Build context, convert responses to storage format

---

## Request Flow

### Non-Streaming Request Flow

```
┌──────────┐     ┌──────────────┐     ┌──────────────────┐     ┌─────────────┐
│  Client  │────▶│ HTTP Server  │────▶│ Auth Middleware  │────▶│   Handler   │
└──────────┘     └──────────────┘     └──────────────────┘     └──────┬──────┘
                                                                      │
                       ┌──────────────────────────────────────────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Parse & Validate│
              │ Request Body    │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐     ┌──────────────────┐
              │ Check for       │────▶│  Store.Get()     │
              │ previous_resp_id│     │  (if provided)   │
              └────────┬────────┘     └──────────────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Build Context   │
              │ Timeline        │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Router.Route()  │
              │ (Select         │
              │  Provider)      │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Provider.       │
              │ CreateResponse()│
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐     ┌──────────────────┐
              │ Transform to    │────▶│  Store.Put()     │
              │ Unified Format  │     │  (if store=true) │
              └────────┬────────┘     └──────────────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Return JSON     │
              │ Response        │
              └────────┬────────┘
                       │
                       ▼
┌──────────┐     ┌──────────────┐
│  Client  │◀────│ HTTP Server  │
└──────────┘     └──────────────┘
```

### Streaming Request Flow (SSE)

```
┌──────────┐     ┌──────────────┐     ┌──────────────────┐     ┌─────────────┐
│  Client  │────▶│ HTTP Server  │────▶│ Auth Middleware  │────▶│   Handler   │
└──────────┘     └──────────────┘     └──────────────────┘     └──────┬──────┘
                                                                      │
                       ┌──────────────────────────────────────────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Parse Request   │
              │ (stream=true)   │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐     ┌──────────────────┐
              │ Hydrate Context │────▶│ Store.Get()      │
              │ (if needed)     │     └──────────────────┘
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Router.         │
              │ CreateResponse- │
              │ Stream()        │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ Initialize SSE  │
              │ Writer          │
              │ (text/event-    │
              │  stream)        │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │ stream.Recv()   │◀────┐
              │ (Loop)          │     │
              └────────┬────────┘     │
                       │              │
              ┌────────▼────────┐     │
              │ Write SSE Event │─────┤
              │ (response.event)│     │
              └────────┬────────┘     │
                       │              │
              ┌────────▼────────┐     │
              │ EOF or Done?    │─────┘
              └────────┬────────┘
                       │ Yes
                       ▼
              ┌─────────────────┐
              │ Write Done      │
              │ Event           │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐     ┌──────────────────┐
              │ Aggregate       │────▶│ Store.Put()      │
              │ Final Response  │     └──────────────────┘
              └────────┬────────┘
                       │
                       ▼
┌──────────┐     ┌──────────────┐
│  Client  │◀────│ Close Stream │
└──────────┘     └──────────────┘
```

### Request Flow Details

1. **HTTP Request Arrival**
   - Request arrives at `/responses` or `/v1/responses`
   - Middleware chain processes: Request ID, logging, recovery, CORS
   - Auth middleware validates Bearer token (if enabled and required)

2. **Handler Processing**
   - `CreateResponseHandler` parses the JSON body into `CreateResponseRequest`
   - Validates required fields (model cannot be empty)

3. **Context Hydration** (if `previous_response_id` provided)
   - Fetches stored timeline from store (Memory or Redis)
   - Merges stored context with new input using `BuildContextTimeline`
   - Returns 404 if `previous_response_id` not found

4. **Provider Selection**
   - Router resolves model alias to target model
   - Applies model defaults from configuration
   - Selects provider using load balancing strategy
   - Filters to healthy providers only

5. **Upstream API Call**
   - Provider transforms request to provider-specific format
   - Makes API call to upstream service
   - For streaming: returns `ResponseStream` interface
   - For non-streaming: returns complete `Response`

6. **Response Transformation**
   - Provider-specific response transformed to unified `Response` format
   - All providers return consistent output structure

7. **Storage** (if `store=true`)
   - Response converted to timeline via `ResponseToTimeline`
   - Stored with unique `resp_` prefixed ID
   - TTL applied (if configured)

8. **Response Delivery**
   - Non-streaming: JSON response returned
   - Streaming: SSE events written until completion

---

## Provider Interface

The provider interface (`internal/providers/provider.go`) defines the contract for all LLM backends:

```go
// Package providers defines the provider interface for LLM backends.
package providers

import (
	"context"
	"io"

	"github.com/cosineai/jalla/internal/types"
)

// Provider is the interface for LLM providers (backends).
// This matches the Backend trait from the Rust implementation.
type Provider interface {
	// Name returns a human-readable name for this provider.
	Name() string

	// Supports returns true if this provider can serve the given model.
	Supports(model string) bool

	// CreateResponse sends a request and returns a response.
	CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error)

	// CreateResponseStream sends a request and returns a streaming response.
	CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (ResponseStream, error)
}
```

### ResponseStream Interface

Streaming responses implement the `ResponseStream` interface:

```go
// ResponseStream represents a streaming response from a provider.
type ResponseStream interface {
	// Recv receives the next event from the stream.
	// Returns io.EOF when the stream is complete.
	Recv() (*types.ResponseStreamEvent, error)

	// Close closes the stream.
	Close() error
}
```

### UpstreamError Structure

For failover decisions, providers return `UpstreamError`:

```go
// UpstreamError represents an error from an upstream provider.
type UpstreamError struct {
	// StatusCode is the HTTP status code.
	StatusCode int

	// Message is the error message.
	Message string

	// RetryAfterSeconds is the value from the Retry-After header.
	RetryAfterSeconds *int
}

func (e *UpstreamError) Error() string {
	return e.Message
}

// DefaultTriggerStatuses are the default HTTP status codes that trigger failover.
var DefaultTriggerStatuses = []int{429, 500, 502, 503, 504}
```

### Provider Implementation Example: OpenAI

```go
// OpenAIProvider implements the providers.Provider interface for OpenAI.
type OpenAIProvider struct {
	client  openai.Client
	baseURL string
	apiKey  string
}

// Name returns the provider's identifier name.
func (p *OpenAIProvider) Name() string {
	return "openai"
}

// Supports reports whether this provider can handle the given model.
func (p *OpenAIProvider) Supports(model string) bool {
	prefixes := []string{"gpt-", "o1", "o3", "o4"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

// CreateResponse sends a non-streaming request to OpenAI.
func (p *OpenAIProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	params := ToOpenAIRequest(req)
	resp, err := p.client.Responses.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("openai api error: %w", err)
	}
	return FromOpenAIResponse(resp), nil
}

// CreateResponseStream sends a streaming request to OpenAI.
func (p *OpenAIProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	params := ToOpenAIRequest(req)
	stream := p.client.Responses.NewStreaming(ctx, params)
	return &openAIResponseStream{stream: stream}, nil
}
```

---

## Router with Failover

The router (`internal/providers/router/router.go`) provides intelligent request routing with load balancing and failover capabilities.

### Router Structure

```go
// Router routes requests to providers based on model and configuration.
type Router struct {
	providers       map[string]providers.Provider
	config          RouterConfig
	loadBalancer    LoadBalancer
	healthChecker   HealthChecker
	modelCache      map[string]cacheEntry // Cache for resolved models
	modelCacheMu    sync.RWMutex
	logger          *slog.Logger
}
```

### Router Configuration

```go
// RouterConfig holds the configuration for the provider router.
type RouterConfig struct {
	// ProviderConfigs maps provider names to their configurations.
	ProviderConfigs map[string]ProviderConfig `json:"provider_configs"`

	// ModelRouting maps model aliases to their routing configurations.
	ModelRouting map[string]ModelConfig `json:"model_routing"`

	// FailoverRules defines failover behavior for specific models or aliases.
	FailoverRules []FailoverConfig `json:"failover_rules"`

	// LoadBalancerConfig specifies the load balancing strategy.
	LoadBalancerConfig LoadBalancerConfig `json:"load_balancer"`
}

// ModelConfig holds configuration for a model alias.
type ModelConfig struct {
	Alias       string                 `json:"alias"`
	TargetModel string                 `json:"target_model"`
	Provider    string                 `json:"provider,omitempty"` // Empty = auto-select
	Defaults    map[string]interface{} `json:"defaults,omitempty"`
}
```

### Load Balancing Strategies

```go
// LoadBalancer selects a provider from a list of candidates.
type LoadBalancer interface {
	Select(providers []providers.Provider) providers.Provider
}

// Strategies:
// - RoundRobin: Cycles through providers sequentially
// - Random: Randomly selects a provider
// - Weighted: Selects based on configured weights
```

### FailoverProvider Wrapper

The `FailoverProvider` wraps a primary provider with automatic fallback:

```go
// FailoverProvider wraps a primary provider with fallback providers.
type FailoverProvider struct {
	primary         providers.Provider
	fallbacks       []providers.Provider
	triggerStatuses []int          // HTTP codes triggering failover
	maxAttempts     int            // Max retries per fallback
	ttftTimeout     time.Duration  // Time To First Token timeout
	logger          *slog.Logger
}
```

### Failover Configuration

```go
// FailoverConfig defines failover behavior for a model or alias.
type FailoverConfig struct {
	Model           string                  `json:"model"`
	Primary         string                  `json:"primary"`
	Fallbacks       []FailoverBackendConfig `json:"fallbacks"`
	TriggerStatuses []int                   `json:"trigger_statuses,omitempty"`
	MaxAttempts     int                     `json:"max_attempts,omitempty"`
}
```

### TTFT (Time to First Token) Monitoring

For streaming requests, the failover wrapper monitors TTFT:

```go
// TTFT timeout triggers failover if no first chunk received within timeout
const defaultTTFTTimeout = 60 * time.Second

// The ttftStreamWrapper monitors first chunk timing:
type ttftStreamWrapper struct {
	stream     providers.ResponseStream
	provider   *FailoverProvider
	timeout    time.Duration
	firstChunk bool
}

// Recv implements ResponseStream.Recv with TTFT monitoring.
func (w *ttftStreamWrapper) Recv() (*types.ResponseStreamEvent, error) {
	if w.firstChunk {
		w.firstChunk = false
		// Use select with timeout to detect TTFT issues
		select {
		case result := <-done:
			return result.chunk, result.err
		case <-time.After(w.timeout):
			// TTFT timeout - trigger failover
			atomic.AddUint64(&globalStats.TTFTTimeouts, 1)
			return w.failoverAndRecv()
		}
	}
	return w.stream.Recv()
}
```

### Failover Statistics

```go
// FailoverStats tracks failover statistics.
type FailoverStats struct {
	TotalFailovers   uint64
	SuccessfulFails  uint64
	FailedFailovers  uint64
	TTFTTimeouts     uint64
}
```

---

## Store Abstraction

The store package (`internal/store/`) provides storage backends for response timelines, enabling the `previous_response_id` feature.

### Store Interface

```go
// Package store provides storage backends for response timelines.
package store

// Store defines the interface for response storage backends.
type Store interface {
	// Get retrieves a response timeline by ID.
	// Returns ErrNotFound if the timeline does not exist.
	Get(ctx context.Context, id string) ([]types.InputItem, error)

	// Put stores a response timeline by ID.
	// Overwrites any existing entry with the same ID.
	Put(ctx context.Context, id string, items []types.InputItem) error

	// Delete removes a stored response timeline.
	// Returns nil if the timeline does not exist (idempotent).
	Delete(ctx context.Context, id string) error

	// Exists checks if a response timeline exists in the store.
	Exists(ctx context.Context, id string) (bool, error)
}
```

### MemoryStore Implementation

In-memory storage with LRU eviction and TTL:

```go
// MemoryStore provides a thread-safe in-memory implementation.
type MemoryStore struct {
	mu         sync.RWMutex
	data       map[string]*memoryStoreEntry
	maxEntries int
	ttlSeconds int64
	policy     evictionPolicy
	closed     bool
}

type memoryStoreEntry struct {
	timeline    Timeline
	accessedAt  int64 // Unix nanoseconds for LRU
	insertedAt  int64
	expiresAt   int64 // Unix seconds, 0 = no expiration
	accessCount int64
}

// Options:
// - WithMaxEntries(max int) - Set capacity limit
// - WithTTL(seconds int64) - Enable TTL expiration
// - WithEvictionPolicy(policy) - LRU (default), Oldest, Random, NoEviction
// - WithBackgroundCleanup(true) - Enable periodic cleanup
```

### RedisStore Implementation

Distributed storage using Redis or Valkey:

```go
// RedisStore provides a Redis/Valkey-backed implementation.
type RedisStore struct {
	client     RedisClient  // Interface for Client or ClusterClient
	ttl        time.Duration
	keyPrefix  string       // Default: "jalla:resp:"
	closed     bool
	isCluster  bool
}

// Supports both single Redis and Redis Cluster:
// - NewRedisStore(redisURL, keyPrefix, ttl, opts...)
// - NewRedisClusterStore(addrs, keyPrefix, ttl, opts...)

// Default configuration:
// - Key prefix: "jalla:resp:"
// - Default TTL: 1 hour
// - Pool size: 10 connections
// - Timeouts: 5s dial, 3s read/write
```

### Timeline Operations

```go
// Timeline is a type alias for conversation history.
type Timeline = []types.InputItem

// BuildContextTimeline merges stored context with new input.
func BuildContextTimeline(req *types.CreateResponseRequest, storedTimeline Timeline) Timeline {
	var result Timeline
	if len(storedTimeline) > 0 {
		result = append(result, storedTimeline...)
	}
	if req != nil {
		newItems := InputItemsFromRequest(req)
		if len(newItems) > 0 {
			result = append(result, newItems...)
		}
	}
	return result
}

// ResponseToTimeline converts a Response's output items into InputItems for storage.
func ResponseToTimeline(resp *types.Response) Timeline {
	if resp == nil || len(resp.Output) == 0 {
		return nil
	}
	var timeline Timeline
	for _, output := range resp.Output {
		if item := OutputItemToInputItem(output); item != nil {
			timeline = append(timeline, *item)
		}
	}
	return timeline
}
```

### Store Configuration

```go
// StoreConfig configures the store backend.
type StoreConfig struct {
	Backend   string        // "memory" or "redis"
	URL       string        // Redis URL (for redis backend)
	KeyPrefix string
	TTL       time.Duration
}

// Factory function:
// store.NewStore(storeConfig) creates appropriate implementation
```

---

## Type System

The types package (`internal/types/`) defines the request/response structures matching the OpenAI Responses API.

### Request Types (`request.go`)

```go
// CreateResponseRequest represents a request to create a response
type CreateResponseRequest struct {
	Model                string          `json:"model"`
	Input                Input           `json:"input"`
	User                 *string         `json:"user,omitempty"`
	PromptCacheKey       *string         `json:"prompt_cache_key,omitempty"`
	PromptCacheRetention *string         `json:"prompt_cache_retention,omitempty"`
	Instructions         *string         `json:"instructions,omitempty"`
	MaxOutputTokens      *uint64         `json:"max_output_tokens,omitempty"`
	Temperature          *float64        `json:"temperature,omitempty"`
	TopP                 *float64        `json:"top_p,omitempty"`
	Tools                []Tool          `json:"tools,omitempty"`
	ToolChoice           json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls    *bool           `json:"parallel_tool_calls,omitempty"`
	Stream               *bool           `json:"stream,omitempty"`
	Metadata             json.RawMessage `json:"metadata,omitempty"`
	Store                *bool           `json:"store,omitempty"`
	PreviousResponseID   *string         `json:"previous_response_id,omitempty"`
	Reasoning            json.RawMessage `json:"reasoning,omitempty"`
	Include              []string        `json:"include,omitempty"`
	Text                 json.RawMessage `json:"text,omitempty"`
}

// Input represents polymorphic input (string, []InputItem, or raw JSON).
type Input struct {
	Text     *string
	Items    []InputItem
	RawItems []json.RawMessage
	RawValue json.RawMessage
}
```

### Input Item Types

```go
// InputItem represents a single input item with type discriminator.
type InputItem struct {
	Type               string                   `json:"type"`
	Message            *InputMessage            `json:"-"`
	FunctionCall       *InputFunctionCall       `json:"-"`
	FunctionCallOutput *InputFunctionCallOutput `json:"-"`
	Reasoning          *InputReasoning          `json:"-"`
}

// Supported types:
// - "message": User or assistant message
// - "function_call": Tool invocation
// - "function_call_output": Tool result
// - "reasoning": Reasoning/chain-of-thought content

type InputMessage struct {
	Role    Role           `json:"role"`    // "user", "assistant", "system", "developer"
	Content MessageContent `json:"content"`
	Phase   *string        `json:"phase,omitempty"`
}

type InputFunctionCall struct {
	CallID           string  `json:"call_id"`
	Name             string  `json:"name"`
	Arguments        string  `json:"arguments"`
	ThoughtSignature *string `json:"thought_signature,omitempty"`
}

type InputFunctionCallOutput struct {
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

type InputReasoning struct {
	ID               string        `json:"id,omitempty"`
	Summary          []SummaryText `json:"summary,omitempty"`
	EncryptedContent *string       `json:"encrypted_content,omitempty"`
}
```

### Response Types (`response.go`, `output.go`)

```go
// Response represents an API response.
type Response struct {
	ID        string          `json:"id"`
	Object    string          `json:"object"`     // always "response"
	CreatedAt float64         `json:"created_at"` // unix epoch seconds
	Model     string          `json:"model"`
	Status    ResponseStatus  `json:"status"`
	Output    []OutputItem    `json:"output"`
	Error     *ResponseError  `json:"error,omitempty"`
	Usage     *Usage          `json:"usage,omitempty"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
}

// ResponseStatus values:
const (
	ResponseStatusCompleted  ResponseStatus = "completed"
	ResponseStatusFailed     ResponseStatus = "failed"
	ResponseStatusInProgress ResponseStatus = "in_progress"
	ResponseStatusIncomplete ResponseStatus = "incomplete"
)

// OutputItem represents output with type discriminator.
type OutputItem struct {
	Type         string              `json:"type"`
	Message      *OutputMessage      `json:"-"`
	FunctionCall *OutputFunctionCall `json:"-"`
	Reasoning    *OutputReasoning    `json:"-"`
}

// Supported output types:
// - "message": Assistant message
// - "function_call": Tool call request
// - "reasoning": Reasoning content

type OutputMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"` // always "assistant"
	Content []OutputContent `json:"content"`
	Status  string          `json:"status"`
}

type OutputContent struct {
	Type       string      `json:"type"` // "output_text" or "refusal"
	OutputText *OutputText `json:"-"`
	Refusal    *Refusal    `json:"-"`
}

type OutputFunctionCall struct {
	ID               string  `json:"id"`
	CallID           string  `json:"call_id"`
	Name             string  `json:"name"`
	Arguments        string  `json:"arguments"`
	ThoughtSignature *string `json:"thought_signature,omitempty"`
	Status           string  `json:"status"`
}
```

### Tool Definitions (`tools.go`)

```go
// Tool represents a tool definition with type discriminator.
type Tool struct {
	Type      string        `json:"type"`
	Function  *FunctionTool `json:"-"`
	Custom    *CustomTool   `json:"-"`
	WebSearch *WebSearchTool `json:"-"`
}

// Supported tool types:
// - "function": Function calling tool
// - "custom": Custom tool format
// - "web_search_preview": Web search capability

type FunctionTool struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

type CustomTool struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Format      json.RawMessage `json:"format"`
}

type WebSearchTool struct{} // Empty struct for web_search_preview
```

### Streaming Events

```go
// ResponseStreamEvent represents a single event from a streaming response.
type ResponseStreamEvent struct {
	Type     string          `json:"type"`
	Response *Response       `json:"response,omitempty"`
	Delta    json.RawMessage `json:"delta,omitempty"`
	Done     bool            `json:"done,omitempty"`
}
```

---

## Configuration

Example `config.toml`:

```toml
[server]
bind_addr = ":8787"
require_auth = false

[store]
backend = "memory"  # or "redis"
# url = "redis://localhost:6379/0"
# key_prefix = "jalla:resp:"
# ttl = "1h"

[providers.openai]
enabled = true
base_url = "https://api.openai.com/v1"
# api_key_env = "OPENAI_API_KEY"

[providers.anthropic]
enabled = true
# api_key_env = "ANTHROPIC_API_KEY"

[providers.google]
enabled = true
# api_key_env = "GEMINI_API_KEY"

# Model aliases
[router.model_routing.default]
alias = "default"
target_model = "gpt-4.1"

[router.model_routing.fast]
alias = "fast"
target_model = "claude-3-5-haiku-20241022"
provider = "anthropic"

[router.model_routing.smart]
alias = "smart"
target_model = "claude-3-opus-20240229"

[router.load_balancer]
strategy = "round_robin"  # or "random", "weighted"
```

---

## Environment Variables

| Variable | Description |
|----------|-------------|
| `FIREBASE_PROJECT_ID` | Firebase project for authentication |
| `OPENAI_API_KEY` | OpenAI API key |
| `ANTHROPIC_API_KEY` | Anthropic API key |
| `GEMINI_API_KEY` | Google Gemini API key |
| `JALLA_PORT` / `PORT` | Server port override |
| `JALLA_LOG_LEVEL` | Log level: debug, info, warn, error |

---

## Error Handling

The service uses structured error types for different failure modes:

- `UpstreamError`: Provider API failures with status codes for failover decisions
- `store.ErrNotFound`: Missing `previous_response_id`
- `store.ErrStorageFailed`: Storage operation failures (non-critical)

HTTP status codes returned:
- `200 OK`: Successful response
- `400 Bad Request`: Invalid request body or parameters
- `401 Unauthorized`: Authentication failure
- `404 Not Found`: `previous_response_id` not found
- `502 Bad Gateway`: Provider API error
- `503 Service Unavailable`: No healthy providers available

---

## Monitoring & Health

Health endpoints:
- `GET /health` - Detailed health status including provider availability
- `GET /healthz` - Simple liveness check

Metrics (placeholder endpoint):
- `GET /metrics` - Prometheus format (to be implemented)

Failover statistics accessible via `GetFailoverStats()`.
