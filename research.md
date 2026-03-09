# Jalla Go Migration: Research Report

## Executive Summary

This document outlines the research findings for migrating Jalla from Rust to Go, including official provider SDKs, supporting libraries, and proposed architecture.

---

## 1. Official Provider SDKs

### 1.1 OpenAI SDK
**Library:** `github.com/openai/openai-go`

| Attribute | Details |
|-----------|---------|
| **Latest Version** | v3.21.0 (February 2026) |
| **Go Version** | 1.22+ required |
| **Official Status** | ✅ Official first-party library |
| **License** | Apache 2.0 |
| **GitHub** | https://github.com/openai/openai-go |

**Key Features:**
- Full Responses API support (primary API for agentic AI systems)
- Streaming support via Server-Sent Events
- Tool calling and structured outputs
- File search and web search capabilities
- Built-in retry logic with exponential backoff
- Context-based cancellation support
- Automatic pagination for list endpoints
- Type-safe API with comprehensive error handling

**API Capabilities:**
- `CreateResponse()` - Create responses with full parameter support
- `CreateResponseStream()` - Streaming response generation
- `GetResponse()` - Retrieve response by ID
- `DeleteResponse()` - Delete stored responses
- `ListInputItems()` - Paginated input item listing

**Models Supported:**
- GPT-4o, GPT-4.1, GPT-4.1-mini, GPT-4.1-nano
- GPT-5 series (gpt-5, gpt-5-mini)
- o-series reasoning models (o1, o3, o4-mini)
- Computer-use preview models

**Migration Notes:**
- The SDK uses functional options pattern for configuration
- Streaming returns `*ssestream.Stream[ResponseStreamEvent]`
- Response objects closely match the OpenAI REST API spec

---

### 1.2 Anthropic SDK
**Library:** `github.com/anthropics/anthropic-sdk-go`

| Attribute | Details |
|-----------|---------|
| **Latest Version** | v1.19.0+ |
| **Go Version** | 1.23+ required |
| **Official Status** | ✅ Official first-party library |
| **License** | MIT |
| **Documentation** | https://platform.claude.com/docs/en/api/sdks/go |
| **GitHub** | https://github.com/anthropics/anthropic-sdk-go |

**Key Features:**
- Full Messages API support (Anthropic primary API)
- Streaming via Server-Sent Events
- Tool use (function calling)
- Extended thinking/reasoning modes
- Vision capabilities (image inputs)
- PDF and document support
- Computer use (beta)
- Prompt caching
- Context-based cancellation

**API Capabilities:**
- `CreateMessage()` - Create messages with full parameter support
- `CreateMessageStream()` - Streaming message generation
- `CountTokens()` - Token counting for cost estimation
- `CreateBatch()` - Batch processing

**Models Supported:**
- Claude 4 series (claude-opus-4, claude-sonnet-4, claude-haiku-4)
- Claude 3.7 series (claude-3-7-sonnet-latest)
- Claude 3.5 series (claude-3-5-sonnet, claude-3-5-haiku)
- Legacy: claude-3-opus, claude-3-sonnet, claude-3-haiku

**Migration Notes:**
- Uses functional options pattern
- Message streaming returns `*ssestream.Stream[MessageStreamEvent]`
- Tool use requires specific schema format
- Extended thinking has rate limits separate from standard tokens

---

### 1.3 Google Gemini SDK
**Library:** `google.golang.org/genai`

| Attribute | Details |
|-----------|---------|
| **Latest Version** | v0.x (rapidly evolving) |
| **Go Version** | 1.22+ |
| **Official Status** | ✅ Official Google SDK |
| **License** | Apache 2.0 |
| **GitHub** | https://github.com/googleapis/go-genai |
| **Documentation** | https://pkg.go.dev/google.golang.org/genai |

**Key Features:**
- Unified interface for both Gemini Developer API and Vertex AI
- Streaming support
- Multimodal inputs (text, images, audio, video)
- Function calling (tools)
- Structured outputs / JSON mode
- Caching (context caching for long prompts)
- Batch predictions
- Fine-tuning support

**API Capabilities:**
- `GenerateContent()` - Single-turn generation
- `GenerateContentStream()` - Streaming generation
- `Chat()` - Multi-turn conversations
- `CountTokens()` - Token counting
- `EmbedContent()` - Embedding generation

**Models Supported:**
- Gemini 2.5 series (gemini-2.5-flash, gemini-2.5-pro)
- Gemini 2.0 series (gemini-2.0-flash, gemini-2.0-pro)
- Gemini 1.5 series (gemini-1.5-flash, gemini-1.5-pro)
- Embedding models (text-embedding-004, embedding-001)

**Migration Notes:**
- NEW unified SDK replaces older `github.com/google/generative-ai-go` (deprecated)
- Can target either Developer API or Vertex AI via configuration
- Content model uses `genai.Content` with `genai.Part` slices
- Function declarations use `genai.FunctionDeclaration`

---

## 2. Supporting Libraries

### 2.1 HTTP Router/Framework

**Recommendation: `github.com/go-chi/chi/v5`**

| Library | Performance | Features | Ecosystem | Recommendation |
|---------|-------------|----------|-----------|----------------|
| **Chi** | Very Fast | Middleware, Routing | Excellent | ✅ Recommended |
| Gin | Fast | Rich middleware, Validation | Large | Good alternative |
| Echo | Fast | Clean API, Good docs | Large | Good alternative |
| Stdlib (net/http) | Baseline | Minimal | Built-in | Too limited |

**Rationale for Chi:**
- Most idiomatic Go approach (compatible with `net/http`)
- Excellent middleware composition
- Lightweight (minimal dependencies)
- Context-based request handling
- First-class support for middleware chains
- Clean routing with parameter extraction
- Standard library compatible

**Key Chi Features for Jalla:**
```go
r := chi.NewRouter()
r.Use(middleware.Logger)
r.Use(middleware.Recoverer)
r.Use(middleware.RequestID)
r.Post("/responses", createResponseHandler)
r.Get("/responses", websocketUpgradeHandler)
```

---

### 2.2 WebSocket Support

**Recommendation: `github.com/gorilla/websocket`**

| Library | Status | Performance | Features |
|---------|--------|-------------|----------|
| **Gorilla** | Active (new maintainers) | Excellent | Full RFC compliance, compression |
| nhooyr/websocket | Active | Excellent | Modern API, context support |
| golang.org/x/net/websocket | Deprecated | Good | Limited features |

**Rationale:**
- Gorilla is the de-facto standard with proven reliability
- Recently gained new maintainers (Coder)
- Excellent performance characteristics
- Well-tested in production at scale

**Alternative:** `github.com/coder/websocket` (formerly nhooyr) has a more modern API with better context support if preferred.

---

### 2.3 Server-Sent Events (SSE)

**Recommendation: Custom implementation or `github.com/tmaxmax/go-sse`**

**Options:**
1. **Custom implementation** - SSE is simple enough to implement directly (~50 lines)
2. **`github.com/tmaxmax/go-sse`** - Full spec compliance, minimal dependencies
3. **`github.com/r3labs/sse`** - Client/server library

**Recommendation:** Implement SSE streaming manually for full control, as OpenAI and Anthropic SDKs return their own streaming types that need transformation anyway.

---

### 2.4 Redis/Valkey Client

**Recommendation: `github.com/redis/go-redis/v9`**

| Library | Status | Performance | Features |
|---------|--------|-------------|----------|
| **go-redis v9** | Official | Excellent | Cluster, Sentinel, Pipelining |
| rueidis | Community | Excellent (faster) | Client-side caching, auto-pipelining |
| redigo | Legacy | Good | Stable but less active |

**Rationale:**
- go-redis is the official Redis client
- Excellent documentation and community support
- Full feature set (clustering, sentinel, streams)
- Easy migration path for Valkey (API-compatible)

**Alternative:** `github.com/redis/rueidis` for extreme performance needs (client-side caching, auto-pipelining, lower allocations).

---

### 2.5 Configuration Management

**Recommendation: `github.com/spf13/viper`**

| Library | Status | Features |
|---------|--------|----------|
| **Viper** | Mature | TOML, YAML, JSON, ENV, flags, hot reload |
| koanf | Modern | Lightweight, modular |
| envconfig | Simple | ENV-only |

**Rationale:**
- Proven in production (used by Hugo, Cobra)
- Supports TOML (current Rust config format)
- Environment variable override support
- Configuration watching for hot reloads
- Hierarchical configuration

**Viper v1.20.0+** includes major improvements and breaking changes cleanup.

---

### 2.6 Structured Logging

**Recommendation: `log/slog` (stdlib)** with `github.com/phsym/console-slog` for development

| Library | Stdlib? | Performance | Features |
|---------|---------|-------------|----------|
| **log/slog** | ✅ Yes (1.21+) | Good | Structured, levels, attributes |
| zap | No | Excellent | Very fast, low allocations |
| zerolog | No | Excellent | Zero allocations, JSON focused |

**Rationale:**
- slog is now part of Go standard library
- Good enough performance for most use cases
- No external dependencies
- Easy to swap for zap/zerolog later if needed

---

### 2.7 Authentication

**Firebase Admin SDK:** `firebase.google.com/go/v4`

| Attribute | Details |
|-----------|---------|
| **Version** | v4.x |
| **Go Version** | 1.23+ |
| **Status** | Official Google SDK |

**Features:**
- JWT token verification
- User management
- Custom token minting
- Session cookie verification

---

### 2.8 Metrics/Observability

**Recommendation: `github.com/prometheus/client_golang`**

Standard Prometheus client for metrics collection:
- Counter, Gauge, Histogram, Summary metrics
- HTTP middleware for request metrics
- Custom metric registration

**Alternative for tracing:** OpenTelemetry Go SDK (`go.opentelemetry.io/otel`)

---

### 2.9 Testing

**Go Standard Testing + Additional Libraries:**

| Library | Purpose |
|---------|---------|
| `testing` (stdlib) | Unit tests, benchmarks |
| `github.com/stretchr/testify` | Assertions, mocks, test suites |
| `github.com/httpexpect` | HTTP API testing |
| `github.com/testcontainers/testcontainers-go` | Integration tests with real services |

---

## 3. Proposed Go Module Structure

```
jalla/
├── cmd/
│   └── server/
│       └── main.go              # Application entry point
├── internal/
│   ├── config/
│   │   ├── config.go            # Configuration structures
│   │   └── loader.go            # Viper-based config loading
│   ├── types/
│   │   ├── request.go           # CreateResponseRequest
│   │   ├── response.go          # Response types
│   │   ├── input.go             # Input items (messages, function calls)
│   │   ├── output.go            # Output items
│   │   ├── tools.go             # Tool definitions
│   │   └── usage.go             # Token usage tracking
│   ├── server/
│   │   ├── server.go            # HTTP server setup
│   │   ├── handlers.go          # Request handlers
│   │   ├── middleware.go        # Auth, logging, metrics middleware
│   │   ├── websocket.go         # WebSocket upgrade handling
│   │   └── sse.go               # SSE streaming utilities
│   ├── providers/
│   │   ├── provider.go          # Provider interface definition
│   │   ├── openai/
│   │   │   ├── client.go        # OpenAI SDK wrapper
│   │   │   ├── transform.go     # Request/response transformations
│   │   │   └── stream.go        # Streaming handling
│   │   ├── anthropic/
│   │   │   ├── client.go        # Anthropic SDK wrapper
│   │   │   ├── transform.go     # Anthropic -> Responses API conversion
│   │   │   └── stream.go        # Streaming handling
│   │   ├── gemini/
│   │   │   ├── client.go        # Gemini SDK wrapper
│   │   │   ├── transform.go     # Gemini -> Responses API conversion
│   │   │   └── stream.go        # Streaming handling
│   │   └── router/
│   │       ├── router.go        # Provider routing logic
│   │       ├── failover.go      # Failover/retry logic
│   │       └── loadbalance.go   # Load balancing
│   ├── store/
│   │   ├── store.go             # Response store interface
│   │   ├── memory.go            # In-memory implementation
│   │   └── redis.go             # Redis/Valkey implementation
│   ├── auth/
│   │   ├── firebase.go          # Firebase auth middleware
│   │   └── token.go             # JWT verification
│   ├── analytics/
│   │   ├── events.go            # Analytics event types
│   │   ├── tinybird.go          # Tinybird integration
│   │   └── logger.go            # Event logging
│   └── metrics/
│       ├── metrics.go           # Prometheus metrics
│       └── middleware.go        # HTTP metrics collection
├── pkg/
│   └── responses/               # Public types (if needed for clients)
├── go.mod
├── go.sum
└── config.toml                # Example configuration
```

---

## 4. Dependencies Summary

### Core Dependencies

```go
module github.com/cosineai/jalla

go 1.23

require (
    // Provider SDKs
    github.com/openai/openai-go/v3 v3.21.0
    github.com/anthropics/anthropic-sdk-go v1.19.0
    google.golang.org/genai v0.x.x
    
    // HTTP and WebSocket
    github.com/go-chi/chi/v5 v5.2.0
    github.com/gorilla/websocket v1.5.3
    
    // Configuration
    github.com/spf13/viper v1.20.0
    
    // Authentication
    firebase.google.com/go/v4 v4.15.0
    
    // Storage
    github.com/redis/go-redis/v9 v9.7.0
    
    // Metrics
    github.com/prometheus/client_golang v1.20.5
    
    // Testing
    github.com/stretchr/testify v1.10.0
    
    // Utilities
    github.com/google/uuid v1.6.0
)
```

---

## 5. Architecture Overview

### Request Flow

```
Client -> Chi Router (Auth, Metrics, Logging) -> Handler
    -> Provider Router -> Provider Client (OpenAI/Anthropic/Gemini)
    -> Transform (if needed) -> Response Handler
    -> Streaming (SSE/WS) or JSON Response
    -> Store & Analytics
```

### Core Type Mappings

#### OpenAI (Native Passthrough)
| Rust Type | Go Type | Library |
|-----------|---------|---------|
| `CreateResponseRequest` | `openai.ResponseNewParams` | openai-go |
| `Response` | `openai.Response` | openai-go |
| `Input` | `openai.ResponseNewParamsInput` | openai-go |
| `Tool` | `openai.ToolUnionParam` | openai-go |

#### Anthropic (Transformation Required)
| Rust Type | Go Type | Transformation |
|-----------|---------|----------------|
| `CreateResponseRequest` | `anthropic.MessageNewParams` | Request adapter |
| `Response` | Custom `Response` | Convert from `anthropic.Message` |
| Streaming | `ssestream.Stream[MessageStreamEvent]` | Transform to OpenAI SSE format |

#### Gemini (Transformation Required)
| Rust Type | Go Type | Transformation |
|-----------|---------|----------------|
| `CreateResponseRequest` | `genai.GenerateContentConfig` | Request adapter |
| `Response` | Custom `Response` | Convert from `genai.GenerateContentResponse` |
| Streaming | `genai.GenerateContentResponseIterator` | Transform to OpenAI SSE format |

---

## 6. Migration Strategy

### Phase 1: Foundation
1. Set up Go module structure
2. Implement configuration loading (Viper)
3. Create core type definitions
4. Set up HTTP server (Chi) with middleware

### Phase 2: OpenAI Provider (Passthrough)
1. Implement OpenAI provider with native SDK
2. Full passthrough for Responses API
3. Streaming support
4. Tests with real OpenAI API

### Phase 3: Anthropic Provider
1. Implement Anthropic SDK integration
2. Build request transformation (Responses API -> Messages API)
3. Build response transformation (Messages API -> Responses API)
4. Streaming transformation
5. Tool calling support

### Phase 4: Gemini Provider
1. Implement Gemini SDK integration
2. Request/response transformations
3. Streaming support
4. Multimodal input handling

### Phase 5: Advanced Features
1. Failover/load balancing
2. WebSocket support
3. Response storage (Redis)
4. Authentication (Firebase)
5. Analytics integration
6. Metrics and monitoring

### Phase 6: Testing & Optimization
1. Integration tests
2. Load testing
3. Performance optimization
4. Documentation

---

## 7. Risk Assessment

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| SDK breaking changes | Medium | High | Pin to specific versions, vendor if needed |
| Performance regression | Medium | High | Benchmark against Rust, optimize hot paths |
| Streaming complexity | High | Medium | Thorough testing, fallback to buffered mode |
| Type transformation bugs | Medium | High | Comprehensive test suite with real payloads |
| Auth migration issues | Low | High | Parallel auth systems during transition |

---

## 8. References

### SDK Documentation
- OpenAI Go SDK: https://github.com/openai/openai-go
- Anthropic Go SDK: https://platform.claude.com/docs/en/api/sdks/go
- Google GenAI SDK: https://pkg.go.dev/google.golang.org/genai
- Gemini API: https://ai.google.dev/gemini-api/docs

### Supporting Libraries
- Chi Router: https://github.com/go-chi/chi
- Gorilla WebSocket: https://github.com/gorilla/websocket
- Viper Config: https://github.com/spf13/viper
- go-redis: https://github.com/redis/go-redis
- Prometheus: https://github.com/prometheus/client_golang
- Firebase Admin: https://firebase.google.com/docs/admin/setup

### Go Best Practices
- Standard Project Layout: https://github.com/golang-standards/project-layout
- Effective Go: https://go.dev/doc/effective_go
- Go Code Review Comments: https://go.dev/wiki/CodeReviewComments

---

*Research conducted: 2026-01-20*
*Report version: 1.0*
