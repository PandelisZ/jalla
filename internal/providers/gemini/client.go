// Package gemini implements the Gemini provider for jalla.
package gemini

import (
	"context"
	"errors"
	"io"
	"iter"
	"strings"

	"google.golang.org/genai"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// GeminiProvider implements the providers.Provider interface for Google's Gemini API.
type GeminiProvider struct {
	client  *genai.Client
	baseURL string
	apiKey  string
}

// Option is a functional option for configuring GeminiProvider.
type Option func(*GeminiProvider)

// WithBaseURL sets a custom base URL for the Gemini API.
func WithBaseURL(url string) Option {
	return func(p *GeminiProvider) {
		p.baseURL = url
	}
}

// NewGeminiProvider creates a new Gemini provider with the given API key.
// Additional options can be provided to customize the provider.
func NewGeminiProvider(apiKey string, opts ...Option) *GeminiProvider {
	p := &GeminiProvider{
		apiKey: apiKey,
	}

	// Apply options
	for _, opt := range opts {
		opt(p)
	}

	return p
}

// initClient initializes the genai client if not already initialized.
func (p *GeminiProvider) initClient(ctx context.Context) error {
	if p.client != nil {
		return nil
	}

	config := &genai.ClientConfig{
		APIKey: p.apiKey,
	}
	if p.baseURL != "" {
		config.HTTPClient = nil // Custom endpoint not directly supported, use HTTPClient option
	}

	client, err := genai.NewClient(ctx, config)
	if err != nil {
		return err
	}

	p.client = client
	return nil
}

// Name returns the provider's identifier name.
func (p *GeminiProvider) Name() string {
	return "gemini"
}

// Supports reports whether this provider can handle the given model.
// It returns true for models starting with "gemini".
func (p *GeminiProvider) Supports(model string) bool {
	if model == "" {
		return false
	}
	return strings.HasPrefix(model, "gemini")
}

// CreateResponse sends a non-streaming request to Gemini and returns the complete response.
func (p *GeminiProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	if err := p.initClient(ctx); err != nil {
		return nil, err
	}

	// Build config, model and contents from request
	config, model, contents := ToGeminiRequest(req)

	// Make the API call
	resp, err := p.client.Models.GenerateContent(ctx, model, contents, config)
	if err != nil {
		return nil, err
	}

	// Convert response back to jalla format
	return FromGeminiResponse(resp, req.Model), nil
}

// CreateResponseStream sends a streaming request to Gemini and returns a stream of events.
func (p *GeminiProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	if err := p.initClient(ctx); err != nil {
		return nil, err
	}

	// Build config, model and contents from request
	config, model, contents := ToGeminiRequest(req)

	// Start streaming - returns iter.Seq2
	stream := p.client.Models.GenerateContentStream(ctx, model, contents, config)

	return newGeminiResponseStream(stream, req.Model), nil
}

// geminiResponseStream wraps the Gemini streaming response iterator.
type geminiResponseStream struct {
	stream  iter.Seq2[*genai.GenerateContentResponse, error]
	model   string
	closed  bool
	buffer  []*genai.GenerateContentResponse
	index   int
	done    bool
	err     error
}

// newGeminiResponseStream creates a new response stream from the iterator.
func newGeminiResponseStream(stream iter.Seq2[*genai.GenerateContentResponse, error], model string) *geminiResponseStream {
	s := &geminiResponseStream{
		stream: stream,
		model:  model,
		buffer: make([]*genai.GenerateContentResponse, 0),
	}
	// Collect all responses into buffer
	for resp, err := range stream {
		if err != nil {
			s.err = err
			break
		}
		s.buffer = append(s.buffer, resp)
	}
	s.done = true
	return s
}

// Recv receives the next event from the stream.
func (s *geminiResponseStream) Recv() (*types.ResponseStreamEvent, error) {
	if s.closed {
		return nil, errors.New("stream is closed")
	}

	if s.err != nil {
		return nil, s.err
	}

	if s.index >= len(s.buffer) {
		return nil, io.EOF
	}

	resp := s.buffer[s.index]
	s.index++

	// Check if this is the last item
	isDone := s.index >= len(s.buffer)

	return FromGeminiStreamEvent(resp, s.model, isDone), nil
}

// Close releases resources associated with the stream.
func (s *geminiResponseStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return nil
}

// Ensure GeminiProvider implements the Provider interface.
var _ providers.Provider = (*GeminiProvider)(nil)
