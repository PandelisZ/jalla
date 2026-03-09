// Package openai implements the OpenAI provider for jalla.
package openai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/responses"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// OpenAIProvider implements the providers.Provider interface for OpenAI.
type OpenAIProvider struct {
	client  openai.Client
	baseURL string
	apiKey  string
}

// Option is a functional option for configuring OpenAIProvider.
type Option func(*OpenAIProvider)

// WithBaseURL sets a custom base URL for the OpenAI API.
func WithBaseURL(url string) Option {
	return func(p *OpenAIProvider) {
		p.baseURL = url
	}
}

// NewOpenAIProvider creates a new OpenAI provider with the given API key.
// Additional options can be provided to customize the provider.
func NewOpenAIProvider(apiKey string, opts ...Option) *OpenAIProvider {
	p := &OpenAIProvider{
		apiKey: apiKey,
	}

	// Apply options
	for _, opt := range opts {
		opt(p)
	}

	// Build client options
	clientOpts := []option.RequestOption{
		option.WithAPIKey(apiKey),
	}
	if p.baseURL != "" {
		clientOpts = append(clientOpts, option.WithBaseURL(p.baseURL))
	}

	p.client = openai.NewClient(clientOpts...)
	return p
}

// Name returns the provider's identifier name.
func (p *OpenAIProvider) Name() string {
	return "openai"
}

// Supports reports whether this provider can handle the given model.
// It returns true for models with prefixes: gpt-*, o1*, o3*, o4*.
func (p *OpenAIProvider) Supports(model string) bool {
	if model == "" {
		return false
	}

	// Check against known models first
	if IsSupportedModel(model) {
		return true
	}

	// Check model prefixes
	prefixes := []string{"gpt-", "o1", "o3", "o4"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}

	return false
}

// CreateResponse sends a non-streaming request to OpenAI and returns the complete response.
func (p *OpenAIProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Convert request to OpenAI format
	params := ToOpenAIRequest(req)

	// Make the API call
	resp, err := p.client.Responses.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("openai api error: %w", err)
	}

	// Convert response back to jalla format
	return FromOpenAIResponse(resp), nil
}

// CreateResponseStream sends a streaming request to OpenAI and returns a stream of events.
func (p *OpenAIProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Convert request to OpenAI format
	params := ToOpenAIRequest(req)

	// Start streaming
	stream := p.client.Responses.NewStreaming(ctx, params)

	return &openAIResponseStream{
		stream: stream,
	}, nil
}

// openAIResponseStream wraps the OpenAI streaming response.
type openAIResponseStream struct {
	stream *ssestream.Stream[responses.ResponseStreamEventUnion]
	closed bool
}

// Recv receives the next event from the stream.
func (s *openAIResponseStream) Recv() (*types.ResponseStreamEvent, error) {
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
	return FromOpenAIStreamEvent(event)
}

// Close releases resources associated with the stream.
func (s *openAIResponseStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	s.stream.Close()
	return nil
}

// Ensure OpenAIProvider implements the Provider interface.
var _ providers.Provider = (*OpenAIProvider)(nil)
