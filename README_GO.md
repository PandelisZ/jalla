# Jalla (Go Implementation)

Jalla (Just Another Large Language Aggregator) is a unified LLM API gateway that provides a single OpenAI-compatible endpoint layer for routing requests to multiple upstream providers including OpenAI, Anthropic, and Google Gemini.

## Overview and Architecture

Jalla acts as a middleware transformer with full coverage of the OpenAI Responses API. It provides:

- **Multi-provider routing**: Route requests to OpenAI, Anthropic, and Gemini through a unified interface
- **OpenAI Responses API compatibility**: Supports both `/responses` and legacy `/chat/completions` endpoints
- **Automatic failover**: Configurable load balancing with failover between backends
- **Streaming and WebSocket support**: Real-time streaming responses via SSE and WebSocket
- **Response storage**: Optional persistence layer with memory or Valkey/Redis backends
- **Firebase authentication**: Optional token-based authentication

### Architecture Components

```
┌─────────────────────────────────────────────────────────────┐
│                        Clients                              │
│         (OpenAI SDK, curl, custom applications)             │
└───────────────────────┬─────────────────────────────────────┘
                        │
┌───────────────────────▼─────────────────────────────────────┐
│                      Jalla Gateway                          │
│  ┌─────────────┐  ┌──────────────┐  ┌────────────────────┐ │
│  │   Router    │  │   Provider   │  │  Response Store    │ │
│  │   Config    │──│   Registry   │──│  (Memory/Valkey)   │ │
│  └─────────────┘  └──────────────┘  └────────────────────┘ │
│  ┌─────────────┐  ┌──────────────┐  ┌────────────────────┐ │
│  │  Failover   │  │  Streaming   │  │   Firebase Auth    │ │
│  │   Engine    │  │   Handler    │  │   (Optional)       │ │
│  └─────────────┘  └──────────────┘  └────────────────────┘ │
└──────────┬────────────┬────────────┬───────────────────────┘
           │            │            │
     ┌─────▼────┐ ┌────▼────┐ ┌─────▼─────┐
     │  OpenAI  │ │Anthropic│ │   Gemini  │
     └──────────┘ └─────────┘ └───────────┘
```

## Installation and Setup

### Prerequisites

- **Go 1.24+** (required)
- API keys for at least one supported provider (OpenAI, Anthropic, or Gemini)
- Optional: Valkey/Redis for persistent storage
- Optional: Firebase project for authentication

### Clone and Build

```bash
# Clone the repository
git clone <repository-url>
cd jalla

# Build the server
go build -o jalla-server ./cmd/server/main.go

# Or run directly
go run ./cmd/server/main.go
```

### Dependencies

Key dependencies from `go.mod`:

| Package | Version | Purpose |
|---------|---------|---------|
| `github.com/go-chi/chi/v5` | v5.2.0 | HTTP routing and middleware |
| `github.com/spf13/viper` | v1.20.0 | Configuration management |
| `github.com/gorilla/websocket` | v1.5.3 | WebSocket support |
| `github.com/google/uuid` | v1.6.0 | UUID generation |
| `firebase.google.com/go/v4` | v4.19.0 | Firebase authentication |
| `github.com/redis/go-redis/v9` | v9.18.0 | Valkey/Redis client |
| `github.com/openai/openai-go/v3` | v3.31.0 | OpenAI SDK |
| `github.com/anthropics/anthropic-sdk-go` | v1.36.0 | Anthropic SDK |
| `google.golang.org/genai` | v1.54.0 | Gemini SDK |

## Configuration

Jalla uses TOML configuration files. The server looks for `config.toml` by default, or you can specify a custom path with the `-config` flag.

### Full Configuration Example

```toml
# Jalla configuration file
# Copy this to config.toml and customize for your deployment

[server]
bind_addr = "0.0.0.0:8787"
require_auth = false

[store]
backend = "memory"           # "memory" or "valkey"
# url = "redis://127.0.0.1:6379"
# ttl_secs = 3600
# key_prefix = "jalla:resp:"

[providers.openai]
enabled = true
base_url = "https://api.openai.com"
api_key_env = "OPENAI_API_KEY"
responses_path = "/v1/responses"
chat_completions_path = "/v1/chat/completions"

[providers.anthropic]
enabled = false
base_url = "https://api.anthropic.com"
api_key_env = "ANTHROPIC_API_KEY"
messages_path = "/v1/messages"

[providers.gemini]
enabled = false
base_url = "https://generativelanguage.googleapis.com/v1beta"
api_key_env = "GEMINI_API_KEY"
generate_content_path = "/models/{model}:generateContent"

# Model aliases - map friendly names to provider models
[[model]]
name = "gpt-4.1"
alias = "default"
provider = "openai"

[[model]]
name = "gpt-4.1-mini"
alias = "fast"
provider = "openai"

[[model]]
name = "claude-sonnet-4-6"
alias = "reasoning"
provider = "anthropic"

# Chat completions compatibility mode
[[model]]
name = "gpt-4.1-mini"
alias = "chat-compat"
provider = "openai"
chat_completions = true

# Load balancing and failover rules
[[loadbalancing.rule]]
alias = "default"
primary = "openai"

[[loadbalancing.rule.failover]]
backend = "anthropic"
model = "reasoning"
on_status = [429, 500, 502, 503, 504]

# Pricing metadata (optional, for cost tracking)
[[pricing.model]]
name = "gpt-4.1"
input_per_mtok_usd = 2.00
cached_input_per_mtok_usd = 0.20
output_per_mtok_usd = 8.00

[[pricing.model]]
name = "gpt-4.1-mini"
input_per_mtok_usd = 0.40
cached_input_per_mtok_usd = 0.04
output_per_mtok_usd = 1.60
```

### Configuration Sections Explained

#### `[server]` - Server Settings

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `bind_addr` | string | `0.0.0.0:8787` | HTTP server bind address |
| `require_auth` | boolean | `false` | Whether Firebase authentication is required |

#### `[store]` - Response Storage

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `backend` | string | `memory` | Storage backend: `memory` or `valkey` |
| `url` | string | - | Valkey/Redis connection URL (required for valkey) |
| `ttl_secs` | integer | 0 | TTL for stored responses (0 = no expiration) |
| `key_prefix` | string | `jalla:resp:` | Key prefix for stored responses |

#### `[providers.openai]` - OpenAI Provider

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `enabled` | boolean | `true` | Whether this provider is active |
| `base_url` | string | `https://api.openai.com` | OpenAI API base URL |
| `api_key_env` | string | `OPENAI_API_KEY` | Environment variable for API key |
| `responses_path` | string | `/v1/responses` | OpenAI Responses API path |
| `chat_completions_path` | string | `/v1/chat/completions` | Chat completions path |

#### `[providers.anthropic]` - Anthropic Provider

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `enabled` | boolean | `false` | Whether this provider is active |
| `base_url` | string | `https://api.anthropic.com` | Anthropic API base URL |
| `api_key_env` | string | `ANTHROPIC_API_KEY` | Environment variable for API key |
| `messages_path` | string | `/v1/messages` | Messages API path |

#### `[providers.gemini]` - Google Gemini Provider

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `enabled` | boolean | `false` | Whether this provider is active |
| `base_url` | string | `https://generativelanguage.googleapis.com/v1beta` | Gemini API base URL |
| `api_key_env` | string | `GEMINI_API_KEY` | Environment variable for API key |
| `generate_content_path` | string | `/models/{model}:generateContent` | Content generation path |

#### `[[model]]` - Model Aliases

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | Yes | Provider's model identifier |
| `alias` | string | Yes | Friendly alias used in requests |
| `provider` | string | Yes | Provider name: `openai`, `anthropic`, or `gemini` |
| `chat_completions` | boolean | No | Use chat completions mode instead of responses |

#### `[[loadbalancing.rule]]` - Failover Configuration

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `alias` | string | Yes | Model alias to apply rule to |
| `primary` | string | Yes | Primary provider backend |
| `failover` | array | No | Array of failover backends |

#### `[[loadbalancing.rule.failover]]` - Failover Backend

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `backend` | string | Yes | Failover provider name |
| `model` | string | Yes | Model alias to use on failover |
| `on_status` | array | Yes | HTTP status codes that trigger failover |

#### `[[pricing.model]]` - Pricing Metadata

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | Yes | Model name |
| `input_per_mtok_usd` | float | Yes | Input tokens cost per million |
| `cached_input_per_mtok_usd` | float | No | Cached input tokens cost per million |
| `output_per_mtok_usd` | float | Yes | Output tokens cost per million |

## Environment Variables

### Required Provider API Keys

| Variable | Description | Required For |
|----------|-------------|--------------|
| `OPENAI_API_KEY` | OpenAI API key | OpenAI provider |
| `ANTHROPIC_API_KEY` | Anthropic API key | Anthropic provider |
| `GEMINI_API_KEY` | Google Gemini API key | Gemini provider |

### Optional Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `FIREBASE_PROJECT_ID` | Firebase project ID for authentication | - |
| `JALLA_PORT` | Server port (overrides config) | `8787` |
| `PORT` | Alternative port variable | `8787` |
| `JALLA_LOG_LEVEL` | Log level: `debug`, `info`, `warn`, `error` | `info` |

### Provider-Specific API Key Variables

You can use custom environment variable names by setting `api_key_env` in the provider configuration:

```toml
[providers.openai]
api_key_env = "MY_CUSTOM_OPENAI_KEY"
```

Then set:
```bash
export MY_CUSTOM_OPENAI_KEY="sk-..."
```

## Provider Setup

### OpenAI Setup

1. Get your API key from [OpenAI Platform](https://platform.openai.com/api-keys)
2. Set the environment variable:
   ```bash
   export OPENAI_API_KEY="sk-..."
   ```
3. Enable OpenAI in config:
   ```toml
   [providers.openai]
   enabled = true
   ```

**Supported Models**: `gpt-4o`, `gpt-4o-mini`, `gpt-4.1`, `gpt-4.1-mini`, `o1`, `o3`, `o4-mini`, and other GPT models

### Anthropic Setup

1. Get your API key from [Anthropic Console](https://console.anthropic.com/)
2. Set the environment variable:
   ```bash
   export ANTHROPIC_API_KEY="sk-ant-..."
   ```
3. Enable Anthropic in config:
   ```toml
   [providers.anthropic]
   enabled = true
   ```

**Supported Models**: `claude-sonnet-4-6`, `claude-opus-4`, `claude-3-5-sonnet`, `claude-3-opus`, `claude-3-haiku`

### Gemini Setup

1. Get your API key from [Google AI Studio](https://aistudio.google.com/)
2. Set the environment variable:
   ```bash
   export GEMINI_API_KEY="..."
   ```
3. Enable Gemini in config:
   ```toml
   [providers.gemini]
   enabled = true
   ```

**Supported Models**: `gemini-2.0-flash`, `gemini-1.5-pro`, `gemini-1.5-flash`

### Firebase Authentication (Optional)

1. Create a Firebase project at [Firebase Console](https://console.firebase.google.com/)
2. Set the project ID:
   ```bash
   export FIREBASE_PROJECT_ID="your-project-id"
   ```
3. Enable authentication in config:
   ```toml
   [server]
   require_auth = true
   ```

When authentication is enabled, all API requests must include a valid Firebase ID token in the `Authorization` header:

```bash
curl -H "Authorization: Bearer <firebase-id-token>" ...
```

## Running the Service

### Basic Startup

```bash
# Using default config.toml
go run ./cmd/server/main.go

# With custom config file
go run ./cmd/server/main.go -config /path/to/config.toml

# Or with the built binary
./jalla-server -config /path/to/config.toml
```

### Using Make

```bash
# Build the server
make build

# Run tests
make test

# Run the server
make run

# Debug mode (with verbose logging)
make debug
```

### Docker Deployment

```bash
# Build Docker image
docker build -t jalla:latest .

# Run container
docker run -p 8787:8787 \
  -e OPENAI_API_KEY="$OPENAI_API_KEY" \
  -e JALLA_LOG_LEVEL="info" \
  jalla:latest
```

### Default Configuration

If no config file is specified or found, Jalla starts with sensible defaults:

- **Port**: 8787 (can be overridden with `JALLA_PORT` or `PORT`)
- **Storage**: In-memory
- **Authentication**: Disabled
- **Providers**: OpenAI enabled if `OPENAI_API_KEY` is set

### Health Check Endpoints

```bash
# Basic health check
curl http://localhost:8787/health
# Response: {"status":"healthy","timestamp":"...","version":"0.1.0"}

# Kubernetes health check
curl http://localhost:8787/healthz
# Response: {"status":"ok","timestamp":"..."}
```

## API Endpoints

### OpenAI Responses API

#### POST `/responses` or POST `/v1/responses`

Create a new response from a model.

**Request:**

```bash
curl -X POST http://localhost:8787/v1/responses \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $OPENAI_API_KEY" \
  -d '{
    "model": "default",
    "input": "What is the capital of France?",
    "store": true
  }'
```

**Response:**

```json
{
  "id": "resp_abc123",
  "object": "response",
  "model": "gpt-4.1",
  "status": "completed",
  "output": [
    {
      "type": "message",
      "role": "assistant",
      "content": [
        {
          "type": "output_text",
          "text": "The capital of France is Paris."
        }
      ]
    }
  ]
}
```

#### GET `/responses` or GET `/v1/responses`

WebSocket endpoint for real-time streaming responses.

**JavaScript Client Example:**

```javascript
const ws = new WebSocket('ws://localhost:8787/v1/responses');

ws.onopen = () => {
  ws.send(JSON.stringify({
    model: 'default',
    input: 'Tell me a story',
    stream: true
  }));
};

ws.onmessage = (event) => {
  const data = JSON.parse(event.data);
  console.log(data);
};
```

### Server-Sent Events (Streaming)

For streaming responses via HTTP SSE, set `stream: true`:

```bash
curl -X POST http://localhost:8787/v1/responses \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "input": "Count to 5",
    "stream": true
  }'
```

Response (SSE format):

```
event: response.created
data: {"type":"response.created","response":{"id":"..."}}

event: response.event
data: {"type":"response.event","response":{"output":[{"type":"message",...}]}}

event: response.completed
data: {"type":"response.completed","response":{"status":"completed"},"done":true}

data: [DONE]
```

### Health and Management Endpoints

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/health` | GET | Detailed health check with service status |
| `/healthz` | GET | Simple Kubernetes-compatible health check |
| `/metrics` | GET | Prometheus metrics endpoint (placeholder) |
| `/drain` | POST | Initiate graceful shutdown |

#### GET `/health`

Returns detailed health status including service dependencies.

**Example Response:**

```json
{
  "status": "healthy",
  "timestamp": "2024-01-15T10:30:00Z",
  "version": "0.1.0",
  "services": {
    "server": {"status": "healthy"},
    "store": {"status": "healthy"}
  }
}
```

#### GET `/healthz`

Simple Kubernetes liveness probe.

**Example Response:**

```json
{
  "status": "ok",
  "timestamp": "2024-01-15T10:30:00Z"
}
```

#### POST `/drain`

Initiates graceful shutdown for load balancer integration.

```bash
curl -X POST http://localhost:8787/drain
```

### Conversation Context

Use `previous_response_id` to maintain conversation context:

```bash
# First request
curl -X POST http://localhost:8787/v1/responses \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "input": "My name is Alice",
    "store": true
  }'
# Response: {"id": "resp_abc123", ...}

# Follow-up with context
curl -X POST http://localhost:8787/v1/responses \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "input": "What is my name?",
    "previous_response_id": "resp_abc123",
    "store": true
  }'
```

### Tool Calls

Jalla supports function calling through the OpenAI Responses API format:

```bash
curl -X POST http://localhost:8787/v1/responses \
  -H "Content-Type: application/json" \
  -d '{
    "model": "default",
    "input": "What is the weather in Paris?",
    "tools": [
      {
        "type": "function",
        "function": {
          "name": "get_weather",
          "description": "Get current weather",
          "parameters": {
            "type": "object",
            "properties": {
              "location": {"type": "string"}
            },
            "required": ["location"]
          }
        }
      }
    ]
  }'
```

## Testing Instructions

### Unit Tests

```bash
# Run all tests
go test ./...

# Run tests with coverage
go test -cover ./...

# Run tests with verbose output
go test -v ./...

# Run specific package tests
go test ./internal/server/...
go test ./internal/providers/...
go test ./internal/store/...
```

### End-to-End Tests

E2E tests are located in `tests/e2e/`:

```bash
# Run E2E tests
go test -v ./tests/e2e/...

# Run with race detection
go test -race ./tests/e2e/...
```

### Provider-Specific Tests

```bash
# Test OpenAI provider integration
go test ./internal/providers/openai/...

# Test Anthropic provider integration
go test ./internal/providers/anthropic/...

# Test Gemini provider integration
go test ./internal/providers/gemini/...

# Test router and failover logic
go test ./internal/providers/router/...
```

### Integration Test Example

```go
package main

import (
    "testing"
    "github.com/cosineai/jalla/tests/e2e"
)

func TestBasicResponse(t *testing.T) {
    ts := e2e.StartTestServer(t)
    defer ts.Close()

    req := e2e.SimpleTextRequest("gpt-4", "Hello!")
    resp, err := e2e.PostRequest(ts, "/v1/responses", req)
    if err != nil {
        t.Fatalf("Request failed: %v", err)
    }

    e2e.AssertResponseSuccess(t, resp)
}
```

## Migration Guide from Rust Implementation

### Key Differences

| Aspect | Rust Implementation | Go Implementation |
|--------|---------------------|-------------------|
| **Runtime** | Async Rust (Tokio) | Goroutines |
| **HTTP Framework** | Axum | Chi Router |
| **Config Format** | TOML | TOML (same format) |
| **Storage** | In-memory, Redis | In-memory, Valkey |
| **Authentication** | Firebase | Firebase (same) |

### Configuration Compatibility

The TOML configuration format is **largely compatible** between implementations:

```toml
# Works in both implementations
[server]
bind_addr = "0.0.0.0:8787"

[providers.openai]
enabled = true
api_key_env = "OPENAI_API_KEY"
```

### Environment Variables

Environment variables are **identical** between implementations:

- `OPENAI_API_KEY`
- `ANTHROPIC_API_KEY`
- `GEMINI_API_KEY`
- `FIREBASE_PROJECT_ID`
- `JALLA_PORT`
- `JALLA_LOG_LEVEL`

### Breaking Changes

1. **Rust-specific Logging**: The `RUST_LOG` environment variable is replaced with `JALLA_LOG_LEVEL`:
   ```bash
   # Rust
   RUST_LOG=debug cargo run

   # Go
   JALLA_LOG_LEVEL=debug go run ./cmd/server/main.go
   ```

2. **Debug Flag**: `JALLA_DEBUG_PRETTY_RESPONSE` is not yet implemented in Go

3. **Azure/Vertex Providers**: Not yet implemented in Go (OpenAI, Anthropic, Gemini only)

4. **Build System**: Use `go build` instead of `cargo build`:
   ```bash
   # Rust
   cargo build --release

   # Go
   go build -o jalla-server ./cmd/server/main.go
   ```

### Feature Parity Status

| Feature | Rust | Go | Notes |
|---------|------|-----|-------|
| OpenAI Responses API | ✅ | ✅ | Full support |
| Anthropic Messages API | ✅ | ✅ | Full support |
| Gemini API | ✅ | ✅ | Full support |
| Streaming (SSE) | ✅ | ✅ | Full support |
| WebSocket | ✅ | ✅ | Basic support |
| Response Storage | ✅ | ✅ | Memory & Valkey |
| Firebase Auth | ✅ | ✅ | Full support |
| Load Balancing/Failover | ✅ | ✅ | Full support |
| Chat Completions | ✅ | ✅ | Via ChatCompat provider |
| Azure OpenAI | ✅ | ❌ | Planned |
| Vertex AI | ✅ | ❌ | Planned |
| OpenRouter | ✅ | ❌ | Config schema ready |
| Prometheus Metrics | ✅ | ⚠️ | Placeholder only |

### Migration Checklist

When migrating from Rust to Go implementation:

- [ ] Copy your `config.toml` (compatible format)
- [ ] Verify all environment variables are set
- [ ] Update deployment scripts to use `go build`
- [ ] Test provider integrations
- [ ] Verify failover rules work as expected
- [ ] Update logging configuration
- [ ] Review authentication middleware behavior

### API Compatibility

The Go implementation maintains **full API compatibility** with the Rust version:

- Same endpoint paths (`/responses`, `/v1/responses`)
- Same request/response JSON schema
- Same WebSocket protocol
- Same error response format

Existing clients should work without modification.

---

## License

[Add license information here]

## Contributing

[Add contribution guidelines here]

## Support

[Add support contact information here]
