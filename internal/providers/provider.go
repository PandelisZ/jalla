// Package providers defines the provider interface for LLM backends.
package providers

import (
	"context"
	"io"

	"github.com/pandelisz/jalla/internal/types"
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

// ResponseStream represents a streaming response from a provider.
type ResponseStream interface {
	// Recv receives the next event from the stream.
	// Returns io.EOF when the stream is complete.
	Recv() (*types.ResponseStreamEvent, error)

	// Close closes the stream.
	Close() error
}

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

// IsTriggeringStatus returns true if the status code should trigger failover.
func IsTriggeringStatus(statusCode int, triggerStatuses []int) bool {
	for _, s := range triggerStatuses {
		if s == statusCode {
			return true
		}
	}
	return false
}

// DefaultTriggerStatuses are the default HTTP status codes that trigger failover.
var DefaultTriggerStatuses = []int{429, 500, 502, 503, 504}

// EOF represents end of stream.
var EOF = io.EOF