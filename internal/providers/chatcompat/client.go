// Package chatcompat implements the Chat Completions compatibility provider for jalla.
// This provider translates between the OpenAI Responses API format and the legacy
// Chat Completions API, enabling support for models like gpt-3.5-turbo, gpt-4, etc.
package chatcompat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// ChatCompatProvider implements the providers.Provider interface for legacy OpenAI models
// using the Chat Completions API.
type ChatCompatProvider struct {
	client  openai.Client
	baseURL string
	apiKey  string
}

// Option is a functional option for configuring ChatCompatProvider.
type Option func(*ChatCompatProvider)

// WithBaseURL sets a custom base URL for the OpenAI API.
func WithBaseURL(url string) Option {
	return func(p *ChatCompatProvider) {
		p.baseURL = url
	}
}

// NewChatCompatProvider creates a new Chat Completions compatibility provider with the given API key.
func NewChatCompatProvider(apiKey string, opts ...Option) *ChatCompatProvider {
	p := &ChatCompatProvider{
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
func (p *ChatCompatProvider) Name() string {
	return "chatcompat"
}

// Supports reports whether this provider can handle the given model.
// Returns true for legacy models: gpt-3.5*, gpt-4 (but not gpt-4o, gpt-4.1), gpt-4-32k, gpt-4-turbo*
func (p *ChatCompatProvider) Supports(model string) bool {
	if model == "" {
		return false
	}

	// gpt-3.5 models
	if strings.HasPrefix(model, "gpt-3.5") {
		return true
	}

	// gpt-4 base models
	if model == "gpt-4" || model == "gpt-4-32k" {
		return true
	}

	// gpt-4-* variants (e.g., gpt-4-turbo, gpt-4-0613) but NOT gpt-4o or gpt-4.1
	if strings.HasPrefix(model, "gpt-4-") {
		// Exclude gpt-4o* and gpt-4.1*
		if strings.HasPrefix(model, "gpt-4o") || strings.HasPrefix(model, "gpt-4.1") {
			return false
		}
		return true
	}

	return false
}

// CreateResponse sends a non-streaming request to the Chat Completions API and returns the complete response.
func (p *ChatCompatProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Convert request to Chat Completions format
	params := ToChatCompletionRequest(req)

	// Make the API call
	resp, err := p.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("chat completions api error: %w", err)
	}

	// Convert response back to jalla format
	return FromChatCompletionResponse(resp), nil
}

// CreateResponseStream sends a streaming request to the Chat Completions API and returns a stream of events.
func (p *ChatCompatProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	// Convert request to Chat Completions format
	params := ToChatCompletionRequest(req)

	// Start streaming
	stream := p.client.Chat.Completions.NewStreaming(ctx, params)

	return NewChatCompatResponseStream(stream, req.Model), nil
}

// Ensure ChatCompatProvider implements the Provider interface.
var _ providers.Provider = (*ChatCompatProvider)(nil)
