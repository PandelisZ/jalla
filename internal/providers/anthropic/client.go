// Package anthropic implements the Anthropic provider for jalla.
package anthropic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// AnthropicProvider implements the providers.Provider interface for Anthropic.
type AnthropicProvider struct {
	client  anthropic.Client
	baseURL string
	apiKey  string
}

// Option is a functional option for configuring AnthropicProvider.
type Option func(*AnthropicProvider)

// WithBaseURL sets a custom base URL for the Anthropic API.
func WithBaseURL(url string) Option {
	return func(p *AnthropicProvider) {
		p.baseURL = url
	}
}

// NewAnthropicProvider creates a new Anthropic provider with the given API key.
func NewAnthropicProvider(apiKey string, opts ...Option) *AnthropicProvider {
	p := &AnthropicProvider{
		apiKey: apiKey,
	}
	for _, opt := range opts {
		opt(p)
	}
	clientOpts := []option.RequestOption{
		option.WithAPIKey(apiKey),
	}
	if p.baseURL != "" {
		clientOpts = append(clientOpts, option.WithBaseURL(p.baseURL))
	}
	p.client = anthropic.NewClient(clientOpts...)
	return p
}

// Name returns the provider's identifier name.
func (p *AnthropicProvider) Name() string {
	return "anthropic"
}

// Supports reports whether this provider can handle the given model.
func (p *AnthropicProvider) Supports(model string) bool {
	if model == "" {
		return false
	}
	return strings.HasPrefix(model, "claude-")
}

// CreateResponse sends a non-streaming request to Anthropic and returns the complete response.
func (p *AnthropicProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	params := ToAnthropicRequest(req)
	resp, err := p.client.Messages.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("anthropic api error: %w", err)
	}
	return FromAnthropicResponse(resp), nil
}

// CreateResponseStream sends a streaming request to Anthropic and returns a stream of events.
func (p *AnthropicProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	params := ToAnthropicRequest(req)
	stream := p.client.Messages.NewStreaming(ctx, params)
	return &anthropicResponseStream{
		stream: stream,
	}, nil
}

// anthropicResponseStream wraps the Anthropic streaming response.
type anthropicResponseStream struct {
	stream *ssestream.Stream[anthropic.MessageStreamEventUnion]
	closed bool
}

// Recv receives the next event from the stream.
func (s *anthropicResponseStream) Recv() (*types.ResponseStreamEvent, error) {
	if s.closed {
		return nil, errors.New("stream is closed")
	}
	if !s.stream.Next() {
		if err := s.stream.Err(); err != nil {
			return nil, fmt.Errorf("stream error: %w", err)
		}
		return nil, io.EOF
	}
	event := s.stream.Current()
	return FromAnthropicStreamEvent(event)
}

// Close releases resources associated with the stream.
func (s *anthropicResponseStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	s.stream.Close()
	return nil
}

// Ensure AnthropicProvider implements the Provider interface.
var _ providers.Provider = (*AnthropicProvider)(nil)
