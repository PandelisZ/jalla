// Package e2e provides end-to-end testing infrastructure for the Jalla service.
// This package follows patterns similar to the Rust integration tests in tests/integration/common.rs
// but adapted for Go testing patterns.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/pandelisz/jalla/internal/config"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/providers/router"
	"github.com/pandelisz/jalla/internal/server"
	"github.com/pandelisz/jalla/internal/store"
	"github.com/pandelisz/jalla/internal/types"
)

// =============================================================================
// Test Server Setup and Teardown
// =============================================================================

// TestServer wraps an HTTP test server with mocked providers for E2E testing.
type TestServer struct {
	Server         *http.Server
	Listener       net.Listener
	ProviderRouter *router.Router
	ResponseStore  store.Store
	MockProvider   *mockProvider
}

// StartTestServer creates a test HTTP server with mocked providers.
// Uses a real HTTP server (not httptest) to support streaming/SSE.
func StartTestServer(t *testing.T) *TestServer {
	t.Helper()

	// Create in-memory store
	respStore := CreateTestStore()

	// Create mock provider
	mockProv := newMockProvider("mock", "gpt-4")

	// Create router configuration
	routerConfig := router.RouterConfig{
		ProviderConfigs: map[string]router.ProviderConfig{
			"mock": {Name: "mock", Enabled: true},
		},
		ModelRouting: map[string]router.ModelConfig{
			"gpt-4": {Alias: "gpt-4", TargetModel: "gpt-4"},
		},
	}

	// Create and configure router
	provRouter, err := router.NewRouter(routerConfig, nil)
	if err != nil {
		t.Fatalf("Failed to create router: %v", err)
	}

	if err := provRouter.Register(mockProv); err != nil {
		t.Fatalf("Failed to register mock provider: %v", err)
	}

	// Create server
	srv, err := server.NewServer(&config.Config{}, nil, provRouter, respStore)
	if err != nil {
		t.Fatalf("Failed to create server: %v", err)
	}

	// Create a listener on a random port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}

	// Create HTTP server with the router
	httpServer := &http.Server{Handler: srv.Router}

	// Start server in background
	go func() {
		if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			// Server closed is expected during cleanup
		}
	}()

	return &TestServer{
		Server:         httpServer,
		Listener:       listener,
		ProviderRouter: provRouter,
		ResponseStore:  respStore,
		MockProvider:   mockProv,
	}
}

// URL returns the base URL of the test server.
func (ts *TestServer) URL() string {
	return "http://" + ts.Listener.Addr().String()
}

// Close shuts down the test server and cleans up resources.
func (ts *TestServer) Close() {
	if ts.Server != nil {
		ts.Server.Close()
	}
	if ts.Listener != nil {
		ts.Listener.Close()
	}
}

// SetupMockRouter creates a router with mock providers for testing.
// This is useful when you need to test the router directly without the HTTP layer.
func SetupMockRouter(t *testing.T, models ...string) (*router.Router, *mockProvider) {
	t.Helper()

	if len(models) == 0 {
		models = []string{"gpt-4"}
	}

	routerConfig := router.RouterConfig{
		ProviderConfigs: map[string]router.ProviderConfig{
			"mock": {Name: "mock", Enabled: true},
		},
		ModelRouting: make(map[string]router.ModelConfig),
	}

	for _, model := range models {
		routerConfig.ModelRouting[model] = router.ModelConfig{Alias: model, TargetModel: model}
	}

	provRouter, err := router.NewRouter(routerConfig, nil)
	if err != nil {
		t.Fatalf("Failed to create router: %v", err)
	}

	mockProv := newMockProvider("mock", models...)
	if err := provRouter.Register(mockProv); err != nil {
		t.Fatalf("Failed to register mock provider: %v", err)
	}

	return provRouter, mockProv
}

// CreateTestStore creates an in-memory store for testing.
func CreateTestStore() store.Store {
	return store.NewMemoryStore()
}

// =============================================================================
// Mock Provider Implementations
// =============================================================================

// mockProvider implements the providers.Provider interface for testing.
type mockProvider struct {
	name           string
	supportedModels []string
	responses      map[string]*types.Response
	streams        map[string]*mockStream
	errors         map[string]error
	callCount      int
}

// newMockProvider creates a new mock provider.
func newMockProvider(name string, models ...string) *mockProvider {
	if len(models) == 0 {
		models = []string{"gpt-4"}
	}
	return &mockProvider{
		name:            name,
		supportedModels: models,
		responses:       make(map[string]*types.Response),
		streams:         make(map[string]*mockStream),
		errors:          make(map[string]error),
	}
}

// Name returns the provider name.
func (m *mockProvider) Name() string {
	return m.name
}

// Supports returns true if this provider supports the given model.
func (m *mockProvider) Supports(model string) bool {
	for _, mdl := range m.supportedModels {
		if mdl == model {
			return true
		}
	}
	return false
}

// CreateResponse sends a request and returns a mock response.
func (m *mockProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	m.callCount++

	if err, ok := m.errors[req.Model]; ok {
		return nil, err
	}

	if resp, ok := m.responses[req.Model]; ok {
		return resp, nil
	}

	// Return a default response
	return mockOpenAIResponse("Mock response"), nil
}

// CreateResponseStream sends a request and returns a mock streaming response.
func (m *mockProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	m.callCount++

	if err, ok := m.errors[req.Model]; ok {
		return nil, err
	}

	if stream, ok := m.streams[req.Model]; ok {
		return stream, nil
	}

	// Return a default stream
	events := []*types.ResponseStreamEvent{
		{Type: "response.event", Response: mockOpenAIResponse("Mock streaming response")},
		{Type: "response.completed", Done: true},
	}
	return newMockStream(events), nil
}

// SetResponse sets a mock response for a specific model.
func (m *mockProvider) SetResponse(model string, resp *types.Response) {
	m.responses[model] = resp
}

// SetError sets a mock error for a specific model.
func (m *mockProvider) SetError(model string, err error) {
	m.errors[model] = err
}

// SetStream sets a mock stream for a specific model.
func (m *mockProvider) SetStream(model string, stream *mockStream) {
	m.streams[model] = stream
}

// GetCallCount returns the number of calls made to this provider.
func (m *mockProvider) GetCallCount() int {
	return m.callCount
}

// ResetCallCount resets the call counter.
func (m *mockProvider) ResetCallCount() {
	m.callCount = 0
}

// mockStream implements the providers.ResponseStream interface for testing.
type mockStream struct {
	events []*types.ResponseStreamEvent
	index  int
	closed bool
}

// newMockStream creates a new mock stream with the given events.
func newMockStream(events []*types.ResponseStreamEvent) *mockStream {
	return &mockStream{
		events: events,
		index:  0,
		closed: false,
	}
}

// Recv receives the next event from the stream.
func (m *mockStream) Recv() (*types.ResponseStreamEvent, error) {
	if m.closed {
		return nil, errors.New("stream is closed")
	}

	if m.index >= len(m.events) {
		return nil, providers.EOF
	}

	event := m.events[m.index]
	m.index++
	return event, nil
}

// Close closes the stream.
func (m *mockStream) Close() error {
	m.closed = true
	return nil
}

// =============================================================================
// HTTP Request Helpers
// =============================================================================

// postRequest makes a POST request with a JSON body to the test server.
func postRequest(ts *TestServer, path string, body interface{}) (*http.Response, error) {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	url := ts.URL() + path
	resp, err := http.Post(url, "application/json", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to make POST request: %w", err)
	}

	return resp, nil
}

// parseResponse parses a JSON response into the given target.
func parseResponse(resp *http.Response, target interface{}) error {
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}

	return nil
}

// SSEEvent represents a parsed Server-Sent Event.
type SSEEvent struct {
	EventType string
	Data      json.RawMessage
}

// SSEResponse represents a parsed SSE response with events and any errors.
type SSEResponse struct {
	Events []SSEEvent
	Errors []string
}

// parseSSEResponse parses an SSE streaming response into events and payloads.
func parseSSEResponse(resp *http.Response) (*SSEResponse, error) {
	defer resp.Body.Close()

	result := &SSEResponse{
		Events: []SSEEvent{},
		Errors: []string{},
	}

	scanner := bufio.NewScanner(resp.Body)
	var currentEvent string
	var currentData strings.Builder

	for scanner.Scan() {
		line := scanner.Text()

		// Empty line indicates end of event
		if line == "" {
			if currentEvent != "" || currentData.Len() > 0 {
				data := currentData.String()
				if data != "" && data != "[DONE]" {
					result.Events = append(result.Events, SSEEvent{
						EventType: currentEvent,
						Data:      json.RawMessage(data),
					})
				}
				currentEvent = ""
				currentData.Reset()
			}
			continue
		}

		// Parse event type
		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}

		// Parse data
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if currentData.Len() > 0 {
				currentData.WriteString("\n")
			}
			currentData.WriteString(data)
			continue
		}

		// Unexpected line
		result.Errors = append(result.Errors, fmt.Sprintf("unexpected SSE line: %s", line))
	}

	// Handle final event if file doesn't end with blank line
	if currentEvent != "" || currentData.Len() > 0 {
		data := currentData.String()
		if data != "" && data != "[DONE]" {
			result.Events = append(result.Events, SSEEvent{
				EventType: currentEvent,
				Data:      json.RawMessage(data),
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to scan SSE response: %w", err)
	}

	return result, nil
}

// =============================================================================
// Request Builders
// =============================================================================

// simpleTextRequest creates a basic text request.
func simpleTextRequest(model, text string) *types.CreateResponseRequest {
	return &types.CreateResponseRequest{
		Model: model,
		Input: types.Input{Text: &text},
	}
}

// streamingRequest creates a streaming request.
func streamingRequest(model, text string) *types.CreateResponseRequest {
	stream := true
	return &types.CreateResponseRequest{
		Model:  model,
		Input:  types.Input{Text: &text},
		Stream: &stream,
	}
}

// conversationRequest creates a multi-turn conversation request.
func conversationRequest(model string, messages []Message) *types.CreateResponseRequest {
	items := make([]types.InputItem, len(messages))
	for i, msg := range messages {
		role := types.RoleUser
		switch msg.Role {
		case "assistant":
			role = types.RoleAssistant
		case "system":
			role = types.RoleSystem
		case "developer":
			role = types.RoleDeveloper
		}

		items[i] = types.InputItem{
			Type: "message",
			Message: &types.InputMessage{
				Role:    role,
				Content: types.MessageContent{Text: &msg.Content},
			},
		}
	}

	return &types.CreateResponseRequest{
		Model: model,
		Input: types.Input{Items: items},
	}
}

// Message represents a message in a conversation.
type Message struct {
	Role    string
	Content string
}

// toolCallRequest creates a request with tools.
func toolCallRequest(model, text string, tools []types.Tool) *types.CreateResponseRequest {
	return &types.CreateResponseRequest{
		Model: model,
		Input: types.Input{Text: &text},
		Tools: tools,
	}
}

// CreateFunctionTool creates a function tool for testing.
func CreateFunctionTool(name, description string, parameters json.RawMessage) types.Tool {
	return types.Tool{
		Type: "function",
		Function: &types.FunctionTool{
			Name:        name,
			Description: &description,
			Parameters:  parameters,
		},
	}
}

// =============================================================================
// Response Builders for Mocks
// =============================================================================

// mockOpenAIResponse creates a mock OpenAI response.
func mockOpenAIResponse(text string) *types.Response {
	resp := types.NewResponse("gpt-4")
	resp.Status = types.ResponseStatusCompleted
	resp.Output = []types.OutputItem{
		{
			Type:    "message",
			Message: types.NewOutputMessage(text),
		},
	}
	return resp
}

// mockOpenAIResponseWithToolCall creates a mock OpenAI response with a tool call.
func mockOpenAIResponseWithToolCall(name, arguments string) *types.Response {
	resp := types.NewResponse("gpt-4")
	resp.Status = types.ResponseStatusCompleted
	resp.Output = []types.OutputItem{
		{
			Type:         "function_call",
			FunctionCall: types.NewOutputFunctionCall(name, arguments),
		},
	}
	return resp
}

// mockAnthropicResponse creates a mock Anthropic response.
func mockAnthropicResponse(text string) *types.Response {
	// Anthropic responses follow the same structure as OpenAI in our unified API
	return mockOpenAIResponse(text)
}

// mockChatCompatResponse creates a mock chat completions response.
func mockChatCompatResponse(text string) *types.Response {
	// Chat compatibility responses follow the same structure
	return mockOpenAIResponse(text)
}

// mockGeminiResponse creates a mock Gemini response.
func mockGeminiResponse(text string) *types.Response {
	// Gemini responses follow the same structure in our unified API
	return mockOpenAIResponse(text)
}

// mockFailedResponse creates a failed response.
func mockFailedResponse(model, code, message string) *types.Response {
	return types.FailedResponse(model, code, message)
}

// mockUpstreamError creates an upstream provider error.
func mockUpstreamError(statusCode int, message string) *providers.UpstreamError {
	return &providers.UpstreamError{
		StatusCode: statusCode,
		Message:    message,
	}
}

// mockStreamingEvents creates a slice of streaming events for testing.
func mockStreamingEvents(text string) []*types.ResponseStreamEvent {
	resp := mockOpenAIResponse(text)
	return []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: resp.ID, Object: "response", Model: resp.Model, Status: types.ResponseStatusInProgress},
		},
		{
			Type:     "response.event",
			Response: resp,
		},
		{
			Type: "response.completed",
			Response: &types.Response{
				ID:     resp.ID,
				Object: "response",
				Model:  resp.Model,
				Status: types.ResponseStatusCompleted,
				Output: resp.Output,
			},
			Done: true,
		},
	}
}

// =============================================================================
// Test Assertions
// =============================================================================

// AssertResponseSuccess asserts that a response indicates success.
func AssertResponseSuccess(t *testing.T, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status code %d, got %d", http.StatusOK, resp.StatusCode)
	}
}

// AssertResponseError asserts that a response indicates an error with the expected status code.
func AssertResponseError(t *testing.T, resp *http.Response, expectedStatus int) {
	t.Helper()
	if resp.StatusCode != expectedStatus {
		t.Errorf("Expected status code %d, got %d", expectedStatus, resp.StatusCode)
	}
}

// AssertResponseContains asserts that a response contains the expected text.
func AssertResponseContains(t *testing.T, resp *types.Response, expectedText string) {
	t.Helper()
	found := false
	for _, output := range resp.Output {
		if output.Type == "message" && output.Message != nil {
			for _, content := range output.Message.Content {
				if content.OutputText != nil && strings.Contains(content.OutputText.Text, expectedText) {
					found = true
					break
				}
			}
		}
	}
	if !found {
		t.Errorf("Response does not contain expected text: %s", expectedText)
	}
}

// AssertSSEEventCount asserts that an SSE response has the expected number of events.
func AssertSSEEventCount(t *testing.T, sse *SSEResponse, expectedCount int) {
	t.Helper()
	if len(sse.Events) != expectedCount {
		t.Errorf("Expected %d SSE events, got %d", expectedCount, len(sse.Events))
	}
}

// AssertNoSSEErrors asserts that an SSE response has no errors.
func AssertNoSSEErrors(t *testing.T, sse *SSEResponse) {
	t.Helper()
	if len(sse.Errors) > 0 {
		t.Errorf("SSE response has errors: %v", sse.Errors)
	}
}

// =============================================================================
// Utility Functions
// =============================================================================

// ptr returns a pointer to the given value.
func ptr[T any](v T) *T {
	return &v
}

// mustMarshalJSON marshals a value to JSON, panicking on error.
func mustMarshalJSON(v interface{}) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// mustUnmarshalJSON unmarshals JSON into a value, panicking on error.
func mustUnmarshalJSON(data []byte, v interface{}) {
	if err := json.Unmarshal(data, v); err != nil {
		panic(err)
	}
}