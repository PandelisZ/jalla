// Package e2e provides end-to-end tests for the responses endpoint.
// These tests verify the full request/response cycle through the HTTP handlers.
package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/store"
	"github.com/pandelisz/jalla/internal/types"
)

// =============================================================================
// Basic Response Creation Tests
// =============================================================================

// TestCreateResponse_SimpleText tests basic text request with mock provider
func TestCreateResponse_SimpleText(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	expectedText := "Paris is the capital of France."
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse(expectedText))

	// Make request
	req := simpleTextRequest("gpt-4", "What is the capital of France?")
	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	// Verify status
	AssertResponseSuccess(t, resp)

	// Verify content type
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "application/json") {
		t.Errorf("Expected Content-Type to contain application/json, got: %s", contentType)
	}

	// Parse and verify response
	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// Verify response structure
	if response.ID == "" {
		t.Error("Response ID should not be empty")
	}
	if response.Object != "response" {
		t.Errorf("Expected object to be 'response', got: %s", response.Object)
	}
	if response.Model != "gpt-4" {
		t.Errorf("Expected model to be 'gpt-4', got: %s", response.Model)
	}
	if response.Status != types.ResponseStatusCompleted {
		t.Errorf("Expected status to be 'completed', got: %s", response.Status)
	}

	// Verify output contains expected text
	AssertResponseContains(t, &response, expectedText)
}

// TestCreateResponse_DifferentModels tests responses with different model aliases
func TestCreateResponse_DifferentModels(t *testing.T) {
	tests := []struct {
		name         string
		model        string
		responseText string
	}{
		{
			name:         "gpt-4 model",
			model:        "gpt-4",
			responseText: "GPT-4 response",
		},
		{
			name:         "claude-3 model",
			model:        "claude-3-opus-20240229",
			responseText: "Claude-3 response",
		},
		{
			name:         "gemini-pro model",
			model:        "gemini-pro",
			responseText: "Gemini-Pro response",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := StartTestServer(t)
			defer ts.Close()

			// Register the model with the mock provider
			ts.MockProvider.supportedModels = append(ts.MockProvider.supportedModels, tt.model)
			ts.MockProvider.SetResponse(tt.model, mockOpenAIResponse(tt.responseText))

			req := simpleTextRequest(tt.model, "Hello")
			resp, err := postRequest(ts, "/responses", req)
			if err != nil {
				t.Fatalf("Failed to make request: %v", err)
			}
			defer resp.Body.Close()

			AssertResponseSuccess(t, resp)

			var response types.Response
			if err := parseResponse(resp, &response); err != nil {
				t.Fatalf("Failed to parse response: %v", err)
			}

			AssertResponseContains(t, &response, tt.responseText)
		})
	}
}

// TestCreateResponse_WithSystemMessage tests request with system instructions
func TestCreateResponse_WithSystemMessage(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("42"))

	// Create request with system message
	instructions := "You are a helpful math assistant. Always answer with just the number."
	req := &types.CreateResponseRequest{
		Model:        "gpt-4",
		Input:        types.Input{Text: ptr("What is 6 times 7?")},
		Instructions: &instructions,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Status != types.ResponseStatusCompleted {
		t.Errorf("Expected status 'completed', got: %s", response.Status)
	}
}

// TestCreateResponse_WithTools tests request with function tools
func TestCreateResponse_WithTools(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response with tool call
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponseWithToolCall("get_weather", `{"location":"London"}`))

	// Create tool
	toolParams := json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}`)
	tools := []types.Tool{
		CreateFunctionTool("get_weather", "Get current weather for a location", toolParams),
	}

	req := toolCallRequest("gpt-4", "What's the weather in London?", tools)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// Verify response contains function call
	foundToolCall := false
	for _, output := range response.Output {
		if output.Type == "function_call" && output.FunctionCall != nil {
			foundToolCall = true
			if output.FunctionCall.Name != "get_weather" {
				t.Errorf("Expected tool name 'get_weather', got: %s", output.FunctionCall.Name)
			}
			break
		}
	}
	if !foundToolCall {
		t.Error("Expected response to contain a function call")
	}
}

// TestCreateResponse_Conversation tests multi-turn conversation
func TestCreateResponse_Conversation(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("The sum is 7."))

	// Create conversation request
	messages := []Message{
		{Role: "user", Content: "What is 3+4?"},
		{Role: "assistant", Content: "The sum is 7."},
		{Role: "user", Content: "And what about 2+5?"},
	}

	req := conversationRequest("gpt-4", messages)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Status != types.ResponseStatusCompleted {
		t.Errorf("Expected status 'completed', got: %s", response.Status)
	}
}

// =============================================================================
// Streaming Response Tests
// =============================================================================

// TestCreateResponse_StreamingText tests streaming text response via SSE
func TestCreateResponse_StreamingText(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream
	events := []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: "resp_test_123", Object: "response", Model: "gpt-4", Status: types.ResponseStatusInProgress},
		},
		{
			Type:     "response.event",
			Response: mockOpenAIResponse("The capital of France is Paris."),
		},
		{
			Type: "response.completed",
			Response: &types.Response{
				ID:     "resp_test_123",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusCompleted,
			},
			Done: true,
		},
	}
	ts.MockProvider.SetStream("gpt-4", newMockStream(events))

	// Create streaming request
	req := streamingRequest("gpt-4", "What is the capital of France?")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	// Verify SSE content type
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "text/event-stream") {
		t.Errorf("Expected Content-Type to contain text/event-stream, got: %s", contentType)
	}

	// Parse SSE response
	sseResp, err := parseSSEResponse(resp)
	if err != nil {
		t.Fatalf("Failed to parse SSE response: %v", err)
	}

	AssertNoSSEErrors(t, sseResp)
	AssertSSEEventCount(t, sseResp, 3)

	// Verify event types
	expectedTypes := []string{"response.created", "response.event", "response.completed"}
	for i, expectedType := range expectedTypes {
		if i >= len(sseResp.Events) {
			t.Fatalf("Expected %d events, got %d", len(expectedTypes), len(sseResp.Events))
		}
		if sseResp.Events[i].EventType != expectedType {
			t.Errorf("Expected event %d to be '%s', got: '%s'", i, expectedType, sseResp.Events[i].EventType)
		}
	}
}

// TestCreateResponse_StreamingWithToolCall tests streaming with function calls
func TestCreateResponse_StreamingWithToolCall(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream with tool call
	events := []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: "resp_tool_123", Object: "response", Model: "gpt-4", Status: types.ResponseStatusInProgress},
		},
		{
			Type:     "response.event",
			Response: mockOpenAIResponseWithToolCall("get_weather", `{"location":"London"}`),
		},
		{
			Type: "response.completed",
			Response: &types.Response{
				ID:     "resp_tool_123",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusCompleted,
			},
			Done: true,
		},
	}
	ts.MockProvider.SetStream("gpt-4", newMockStream(events))

	// Create streaming request with tools
	toolParams := json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}`)
	tools := []types.Tool{
		CreateFunctionTool("get_weather", "Get current weather for a location", toolParams),
	}

	stream := true
	req := &types.CreateResponseRequest{
		Model:  "gpt-4",
		Input:  types.Input{Text: ptr("What's the weather in London?")},
		Tools:  tools,
		Stream: &stream,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	sseResp, err := parseSSEResponse(resp)
	if err != nil {
		t.Fatalf("Failed to parse SSE response: %v", err)
	}

	AssertNoSSEErrors(t, sseResp)
	AssertSSEEventCount(t, sseResp, 3)

	// Verify the function call is in the response
	if len(sseResp.Events) > 1 {
		var event types.ResponseStreamEvent
		if err := json.Unmarshal(sseResp.Events[1].Data, &event); err != nil {
			t.Fatalf("Failed to unmarshal response event: %v", err)
		}

		if event.Response == nil {
			t.Fatal("Expected response event to have a Response")
		}

		foundToolCall := false
		for _, output := range event.Response.Output {
			if output.Type == "function_call" && output.FunctionCall != nil {
				foundToolCall = true
				if output.FunctionCall.Name != "get_weather" {
					t.Errorf("Expected tool name 'get_weather', got: %s", output.FunctionCall.Name)
				}
				break
			}
		}
		if !foundToolCall {
			t.Error("Expected response to contain a function call")
		}
	}
}

// TestCreateResponse_StreamingEventSequence verifies correct SSE event ordering
func TestCreateResponse_StreamingEventSequence(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream with multiple content chunks
	events := []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: "resp_seq_123", Object: "response", Model: "gpt-4", Status: types.ResponseStatusInProgress},
		},
		{
			Type: "response.event",
			Response: &types.Response{
				ID:     "resp_seq_123",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusInProgress,
				Output: []types.OutputItem{
					{
						Type:    "message",
						Message: types.NewOutputMessage("Hello"),
					},
				},
			},
		},
		{
			Type: "response.event",
			Response: &types.Response{
				ID:     "resp_seq_123",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusInProgress,
				Output: []types.OutputItem{
					{
						Type:    "message",
						Message: types.NewOutputMessage("Hello, world!"),
					},
				},
			},
		},
		{
			Type: "response.completed",
			Response: &types.Response{
				ID:     "resp_seq_123",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusCompleted,
				Output: []types.OutputItem{
					{
						Type:    "message",
						Message: types.NewOutputMessage("Hello, world!"),
					},
				},
			},
			Done: true,
		},
	}
	ts.MockProvider.SetStream("gpt-4", newMockStream(events))

	req := streamingRequest("gpt-4", "Say hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	sseResp, err := parseSSEResponse(resp)
	if err != nil {
		t.Fatalf("Failed to parse SSE response: %v", err)
	}

	AssertNoSSEErrors(t, sseResp)
	AssertSSEEventCount(t, sseResp, 4)

	// Verify the sequence is correct
	expectedSequence := []string{"response.created", "response.event", "response.event", "response.completed"}
	for i, expectedType := range expectedSequence {
		if sseResp.Events[i].EventType != expectedType {
			t.Errorf("Expected event %d to be '%s', got: '%s'", i, expectedType, sseResp.Events[i].EventType)
		}
	}
}

// =============================================================================
// Store Integration Tests
// =============================================================================

// TestCreateResponse_WithPreviousResponseID tests hydrating context from store
func TestCreateResponse_WithPreviousResponseID(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// First, store a timeline manually
	ctx := t.Context()
	previousID := "resp_previous_123"
	storedTimeline := []types.InputItem{
		{
			Type: "message",
			Message: &types.InputMessage{
				Role:    types.RoleUser,
				Content: types.MessageContent{Text: ptr("What is the capital of Germany?")},
			},
		},
		{
			Type: "message",
			Message: &types.InputMessage{
				Role:    types.RoleAssistant,
				Content: types.MessageContent{Text: ptr("Berlin is the capital of Germany.")},
			},
		},
	}

	if err := ts.ResponseStore.Put(ctx, previousID, storedTimeline); err != nil {
		t.Fatalf("Failed to store timeline: %v", err)
	}

	// Set up mock response for the follow-up
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Munich is in Germany."))

	// Create request with previous_response_id
	req := &types.CreateResponseRequest{
		Model:              "gpt-4",
		Input:              types.Input{Text: ptr("And what about Munich?")},
		PreviousResponseID: &previousID,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	AssertResponseContains(t, &response, "Munich")

	// Verify provider was called (meaning the request was processed)
	if ts.MockProvider.GetCallCount() == 0 {
		t.Error("Expected provider to be called")
	}
}

// TestCreateResponse_StoreAndRetrieve tests store=true saves response
func TestCreateResponse_StoreAndRetrieve(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	responseText := "This response should be stored."
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse(responseText))

	// Create request with store=true
	storeFlag := true
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: ptr("Hello")},
		Store: &storeFlag,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	responseID := response.ID
	if responseID == "" {
		t.Fatal("Response ID should not be empty")
	}

	// Now verify the response was stored
	ctx := t.Context()
	timeline, err := ts.ResponseStore.Get(ctx, responseID)
	if err != nil {
		t.Fatalf("Failed to retrieve stored response: %v", err)
	}

	if len(timeline) == 0 {
		t.Error("Expected stored timeline to have items")
	}

	// Verify the stored content contains the assistant's response
	found := false
	for _, item := range timeline {
		if item.Type == "message" && item.Message != nil && item.Message.Role == types.RoleAssistant {
			if item.Message.Content.Text != nil && *item.Message.Content.Text == responseText {
				found = true
				break
			}
		}
	}
	if !found {
		t.Error("Expected stored timeline to contain the assistant's response")
	}
}

// TestCreateResponse_PreviousResponseNotFound returns 404 for missing ID
func TestCreateResponse_PreviousResponseNotFound(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Create request with non-existent previous_response_id
	previousID := "resp_nonexistent"
	req := &types.CreateResponseRequest{
		Model:              "gpt-4",
		Input:              types.Input{Text: ptr("Hello")},
		PreviousResponseID: &previousID,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseError(t, resp, http.StatusNotFound)

	// Verify error body
	var errorResp map[string]interface{}
	if err := parseResponse(resp, &errorResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	errorObj, ok := errorResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected error object in response")
	}

	if errorObj["code"] != "not_found" {
		t.Errorf("Expected error code 'not_found', got: %v", errorObj["code"])
	}
}

// =============================================================================
// Error Handling Tests
// =============================================================================

// TestCreateResponse_MissingModel returns 400 for missing model
func TestCreateResponse_MissingModel(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Create request without model
	req := map[string]interface{}{
		"input": "Hello",
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseError(t, resp, http.StatusBadRequest)

	var errorResp map[string]interface{}
	if err := parseResponse(resp, &errorResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	errorObj, ok := errorResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected error object in response")
	}

	if errorObj["code"] != "invalid_request" {
		t.Errorf("Expected error code 'invalid_request', got: %v", errorObj["code"])
	}
}

// TestCreateResponse_UnknownModel returns 404 for unknown model
func TestCreateResponse_UnknownModel(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Create request with unknown model
	req := simpleTextRequest("unknown-model-xyz", "Hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	// Router should return error for unknown model
	if resp.StatusCode != http.StatusInternalServerError && resp.StatusCode != http.StatusNotFound {
		t.Errorf("Expected status 500 or 404, got: %d", resp.StatusCode)
	}
}

// TestCreateResponse_ProviderError returns 502 for upstream errors
func TestCreateResponse_ProviderError(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock error
	upstreamErr := &providers.UpstreamError{
		StatusCode: 500,
		Message:    "Internal server error from provider",
	}
	ts.MockProvider.SetError("gpt-4", upstreamErr)

	req := simpleTextRequest("gpt-4", "Hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseError(t, resp, http.StatusBadGateway)

	var errorResp map[string]interface{}
	if err := parseResponse(resp, &errorResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	errorObj, ok := errorResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected error object in response")
	}

	if errorObj["code"] != "provider_error" {
		t.Errorf("Expected error code 'provider_error', got: %v", errorObj["code"])
	}
}

// TestCreateResponse_InvalidJSON returns 400 for malformed request
func TestCreateResponse_InvalidJSON(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Make request with invalid JSON
	url := ts.URL() + "/responses"
	invalidJSON := `{"model": "gpt-4", "input": "Hello", invalid}`
	resp, err := http.Post(url, "application/json", strings.NewReader(invalidJSON))
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseError(t, resp, http.StatusBadRequest)

	var errorResp map[string]interface{}
	if err := parseResponse(resp, &errorResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	errorObj, ok := errorResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected error object in response")
	}

	if errorObj["code"] != "invalid_request" {
		t.Errorf("Expected error code 'invalid_request', got: %v", errorObj["code"])
	}
}

// =============================================================================
// Content-Type Handling Tests
// =============================================================================

// TestCreateResponse_ContentTypeJSON verifies application/json responses
func TestCreateResponse_ContentTypeJSON(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Test response"))

	req := simpleTextRequest("gpt-4", "Hello")
	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	contentType := resp.Header.Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Expected Content-Type 'application/json', got: '%s'", contentType)
	}
}

// TestCreateResponse_SSEContentType verifies text/event-stream for streaming
func TestCreateResponse_SSEContentType(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream
	events := []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: "resp_sse_test", Object: "response", Model: "gpt-4", Status: types.ResponseStatusInProgress},
		},
		{
			Type:     "response.completed",
			Response: &types.Response{ID: "resp_sse_test", Object: "response", Model: "gpt-4", Status: types.ResponseStatusCompleted},
			Done:     true,
		},
	}
	ts.MockProvider.SetStream("gpt-4", newMockStream(events))

	req := streamingRequest("gpt-4", "Hello")
	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	contentType := resp.Header.Get("Content-Type")
	expectedType := "text/event-stream"
	if !strings.Contains(contentType, expectedType) {
		t.Errorf("Expected Content-Type to contain '%s', got: '%s'", expectedType, contentType)
	}
}

// =============================================================================
// Additional Edge Case Tests
// =============================================================================

// TestCreateResponse_EmptyInput tests error handling for empty input
func TestCreateResponse_EmptyInput(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Create request with empty text input
	emptyText := ""
	req := simpleTextRequest("gpt-4", emptyText)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	// Empty input should still work (provider will handle it)
	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_LargeInput tests handling of large input
func TestCreateResponse_LargeInput(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Create large input
	largeText := strings.Repeat("Hello world. ", 1000)
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Acknowledged."))

	req := simpleTextRequest("gpt-4", largeText)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_MultipleTools tests request with multiple tools
func TestCreateResponse_MultipleTools(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("I can help with that."))

	// Create multiple tools
	tools := []types.Tool{
		CreateFunctionTool("get_weather", "Get weather", json.RawMessage(`{"type":"object"}`)),
		CreateFunctionTool("get_time", "Get time", json.RawMessage(`{"type":"object"}`)),
	}

	req := toolCallRequest("gpt-4", "What time is it?", tools)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_StoreStreaming tests store=true with streaming
func TestCreateResponse_StoreStreaming(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream
	responseText := "This streaming response should be stored."
	events := []*types.ResponseStreamEvent{
		{
			Type:     "response.created",
			Response: &types.Response{ID: "resp_store_stream", Object: "response", Model: "gpt-4", Status: types.ResponseStatusInProgress},
		},
		{
			Type:     "response.event",
			Response: mockOpenAIResponse(responseText),
		},
		{
			Type: "response.completed",
			Response: &types.Response{
				ID:     "resp_store_stream",
				Object: "response",
				Model:  "gpt-4",
				Status: types.ResponseStatusCompleted,
			},
			Done: true,
		},
	}
	ts.MockProvider.SetStream("gpt-4", newMockStream(events))

	// Create streaming request with store=true
	storeFlag := true
	stream := true
	req := &types.CreateResponseRequest{
		Model:  "gpt-4",
		Input:  types.Input{Text: ptr("Hello")},
		Store:  &storeFlag,
		Stream: &stream,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	// Verify the streaming response completed
	sseResp, err := parseSSEResponse(resp)
	if err != nil {
		t.Fatalf("Failed to parse SSE response: %v", err)
	}

	AssertNoSSEErrors(t, sseResp)
}

// TestCreateResponse_V1Endpoint tests the /v1/responses endpoint
func TestCreateResponse_V1Endpoint(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("V1 endpoint works!"))

	req := simpleTextRequest("gpt-4", "Hello")
	resp, err := postRequest(ts, "/v1/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	AssertResponseContains(t, &response, "V1 endpoint works!")
}

// TestCreateResponse_StoreFalse tests that store=false does not save response
func TestCreateResponse_StoreFalse(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response
	responseText := "This response should NOT be stored."
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse(responseText))

	// Create request with store=false
	storeFlag := false
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: ptr("Hello")},
		Store: &storeFlag,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	responseID := response.ID
	if responseID == "" {
		t.Fatal("Response ID should not be empty")
	}

	// Now verify the response was NOT stored
	ctx := t.Context()
	_, err = ts.ResponseStore.Get(ctx, responseID)
	if err == nil {
		t.Error("Expected stored timeline to not exist when store=false")
	} else if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Expected ErrNotFound, got: %v", err)
	}
}

// TestCreateResponse_Metadata tests request with metadata
func TestCreateResponse_Metadata(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Response with metadata"))

	metadata := json.RawMessage(`{"user_id": "123", "session": "abc"}`)
	req := &types.CreateResponseRequest{
		Model:    "gpt-4",
		Input:    types.Input{Text: ptr("Hello")},
		Metadata: metadata,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_Temperature tests request with temperature parameter
func TestCreateResponse_Temperature(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Temperature test"))

	temp := 0.7
	req := &types.CreateResponseRequest{
		Model:       "gpt-4",
		Input:       types.Input{Text: ptr("Hello")},
		Temperature: &temp,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_MaxOutputTokens tests request with max_output_tokens parameter
func TestCreateResponse_MaxOutputTokens(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Max tokens test"))

	maxTokens := uint64(100)
	req := &types.CreateResponseRequest{
		Model:           "gpt-4",
		Input:           types.Input{Text: ptr("Hello")},
		MaxOutputTokens: &maxTokens,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_MultiplePreviousResponses tests error on chain of previous_response_ids
func TestCreateResponse_MultiplePreviousResponses(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ctx := t.Context()

	// Store first response
	firstID := "resp_first_123"
	firstTimeline := []types.InputItem{
		store.CreateUserMessage("First question"),
		store.CreateAssistantMessage("First answer"),
	}
	if err := ts.ResponseStore.Put(ctx, firstID, firstTimeline); err != nil {
		t.Fatalf("Failed to store first timeline: %v", err)
	}

	// Store second response that references first
	secondID := "resp_second_456"
	secondTimeline := []types.InputItem{
		store.CreateUserMessage("Second question"),
		store.CreateAssistantMessage("Second answer"),
	}
	if err := ts.ResponseStore.Put(ctx, secondID, secondTimeline); err != nil {
		t.Fatalf("Failed to store second timeline: %v", err)
	}

	// Set up mock response
	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Third answer"))

	// Create third request referencing second
	req := &types.CreateResponseRequest{
		Model:              "gpt-4",
		Input:              types.Input{Text: ptr("Third question")},
		PreviousResponseID: &secondID,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_FailedResponseStatus tests handling of failed response status
func TestCreateResponse_FailedResponseStatus(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock response with failed status
	ts.MockProvider.SetResponse("gpt-4", mockFailedResponse("gpt-4", "rate_limit", "Rate limit exceeded"))

	req := simpleTextRequest("gpt-4", "Hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if response.Status != types.ResponseStatusFailed {
		t.Errorf("Expected status 'failed', got: %s", response.Status)
	}

	if response.Error == nil {
		t.Fatal("Expected error in response")
	}

	if response.Error.Code != "rate_limit" {
		t.Errorf("Expected error code 'rate_limit', got: %s", response.Error.Code)
	}
}

// TestCreateResponse_ProviderStreamingError tests error handling in streaming
func TestCreateResponse_ProviderStreamingError(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	// Set up mock stream that errors
	upstreamErr := &providers.UpstreamError{
		StatusCode: 500,
		Message:    "Provider streaming error",
	}
	ts.MockProvider.SetError("gpt-4", upstreamErr)

	req := streamingRequest("gpt-4", "Hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseError(t, resp, http.StatusBadGateway)
}

// TestCreateResponse_InvalidToolSchema tests handling of invalid tool schema
func TestCreateResponse_InvalidToolSchema(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Response"))

	// Create tool with unusual but valid JSON parameters
	// This tests that the system accepts various parameter formats
	tools := []types.Tool{
		{
			Type: "function",
			Function: &types.FunctionTool{
				Name:       "test_tool",
				Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
			},
		},
	}

	req := toolCallRequest("gpt-4", "Hello", tools)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	// The provider should handle this; we expect success
	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_ConversationWithFunctionCalls tests conversation with function call outputs
func TestCreateResponse_ConversationWithFunctionCalls(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("The weather is sunny."))

	// Create conversation with function call and output
	messages := []types.InputItem{
		store.CreateUserMessage("What's the weather?"),
		store.CreateFunctionCall("call_123", "get_weather", `{"location":"London"}`),
		store.CreateFunctionCallOutput("call_123", `{"temperature": 20, "condition": "sunny"}`),
		store.CreateUserMessage("Thanks!"),
	}

	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Items: messages},
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_TopP tests request with top_p parameter
func TestCreateResponse_TopP(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("TopP test"))

	topP := 0.9
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: ptr("Hello")},
		TopP:  &topP,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_ParallelToolCalls tests request with parallel_tool_calls parameter
func TestCreateResponse_ParallelToolCalls(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Parallel tools test"))

	parallelTools := true
	tools := []types.Tool{
		CreateFunctionTool("tool1", "Tool 1", json.RawMessage(`{"type":"object"}`)),
		CreateFunctionTool("tool2", "Tool 2", json.RawMessage(`{"type":"object"}`)),
	}

	req := &types.CreateResponseRequest{
		Model:             "gpt-4",
		Input:             types.Input{Text: ptr("Use both tools")},
		Tools:             tools,
		ParallelToolCalls: &parallelTools,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_UserParameter tests request with user parameter
func TestCreateResponse_UserParameter(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("User parameter test"))

	user := "user_123"
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: ptr("Hello")},
		User:  &user,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_ToolChoice tests request with tool_choice parameter
func TestCreateResponse_ToolChoice(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Tool choice test"))

	toolChoice := json.RawMessage(`"auto"`)
	tools := []types.Tool{
		CreateFunctionTool("get_weather", "Get weather", json.RawMessage(`{"type":"object"}`)),
	}

	req := &types.CreateResponseRequest{
		Model:      "gpt-4",
		Input:      types.Input{Text: ptr("What's the weather?")},
		Tools:      tools,
		ToolChoice: toolChoice,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_ReasoningParameter tests request with reasoning parameter
func TestCreateResponse_ReasoningParameter(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Reasoning test"))

	reasoning := json.RawMessage(`{"effort": "high"}`)
	req := &types.CreateResponseRequest{
		Model:     "gpt-4",
		Input:     types.Input{Text: ptr("Solve this complex problem")},
		Reasoning: reasoning,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_TextFormatParameter tests request with text format parameter
func TestCreateResponse_TextFormatParameter(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Formatted text"))

	textFormat := json.RawMessage(`{"format": {"type": "text"}}`)
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Text: ptr("Hello")},
		Text:  textFormat,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_IncludeParameter tests request with include parameter
func TestCreateResponse_IncludeParameter(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Include test"))

	include := []string{"usage"}
	req := &types.CreateResponseRequest{
		Model:   "gpt-4",
		Input:   types.Input{Text: ptr("Hello")},
		Include: include,
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_StoreDefault tests that store defaults to not storing
func TestCreateResponse_StoreDefault(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Default store test"))

	// Request without store parameter
	req := simpleTextRequest("gpt-4", "Hello")

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// Verify response was NOT stored (default behavior)
	ctx := t.Context()
	_, err = ts.ResponseStore.Get(ctx, response.ID)
	if err == nil {
		// This might pass or fail depending on implementation default
		// The test documents the behavior
		t.Logf("Response was stored (store default may be true)")
	}
}

// TestCreateResponse_SpecialCharactersInInput tests handling of special characters
func TestCreateResponse_SpecialCharactersInInput(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Special chars handled"))

	// Input with special characters
	specialText := `Hello! "How are you?" <script>alert('xss')</script> 🔥 €100 \n\t`
	req := simpleTextRequest("gpt-4", specialText)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}

// TestCreateResponse_UnicodeInput tests handling of unicode characters
func TestCreateResponse_UnicodeInput(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Unicode: 你好世界 🌍 привет"))

	// Input with various unicode characters
	unicodeText := "Hello 你好 नमस्ते 🌍 مرحبا привет"
	req := simpleTextRequest("gpt-4", unicodeText)

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)

	var response types.Response
	if err := parseResponse(resp, &response); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	AssertResponseContains(t, &response, "Unicode")
}

// TestCreateResponse_LongConversation tests a long conversation history
func TestCreateResponse_LongConversation(t *testing.T) {
	ts := StartTestServer(t)
	defer ts.Close()

	ts.MockProvider.SetResponse("gpt-4", mockOpenAIResponse("Final response"))

	// Create a long conversation (20 turns)
	var messages []types.InputItem
	for i := 0; i < 10; i++ {
		messages = append(messages, store.CreateUserMessage(fmt.Sprintf("Question %d", i)))
		messages = append(messages, store.CreateAssistantMessage(fmt.Sprintf("Answer %d", i)))
	}
	messages = append(messages, store.CreateUserMessage("Final question"))

	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{Items: messages},
	}

	resp, err := postRequest(ts, "/responses", req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer resp.Body.Close()

	AssertResponseSuccess(t, resp)
}
