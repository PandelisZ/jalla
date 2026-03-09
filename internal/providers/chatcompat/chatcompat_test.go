package chatcompat

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v3"
	"github.com/pandelisz/jalla/internal/types"
)

func TestToChatCompletionRequestBasicText(t *testing.T) {
	text := "Hello, GPT!"
	req := &types.CreateResponseRequest{
		Model:           "gpt-4",
		Input:           types.Input{Text: &text},
		MaxOutputTokens: uint64Ptr(1024),
		Temperature:     float64Ptr(0.7),
	}
	params := ToChatCompletionRequest(req)
	if params.Model != "gpt-4" {
		t.Errorf("Expected model gpt-4, got %s", params.Model)
	}
}

func TestToChatCompletionRequestWithMessages(t *testing.T) {
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello")}}},
				{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("Hi there!")}}},
			},
		},
	}
	params := ToChatCompletionRequest(req)
	if len(params.Messages) < 2 {
		t.Errorf("Expected at least 2 messages, got %d", len(params.Messages))
	}
}

func TestToChatCompletionRequestWithSystemMessage(t *testing.T) {
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleSystem, Content: types.MessageContent{Text: strPtr("You are helpful.")}}},
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello")}}},
			},
		},
	}
	params := ToChatCompletionRequest(req)
	if len(params.Messages) < 2 {
		t.Errorf("Expected at least 2 messages, got %d", len(params.Messages))
	}
}

func TestToChatCompletionRequestWithInstructions(t *testing.T) {
	instructions := "Be very helpful"
	text := "Hello"
	req := &types.CreateResponseRequest{
		Model:        "gpt-4",
		Input:        types.Input{Text: &text},
		Instructions: &instructions,
	}
	params := ToChatCompletionRequest(req)

	if len(params.Messages) != 2 {
		t.Fatalf("Expected 2 messages, got %d", len(params.Messages))
	}
}

func TestToChatCompletionRequestWithTools(t *testing.T) {
	paramsSchema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Search for something")}}},
			},
		},
		Tools: []types.Tool{
			{Type: "function", Function: &types.FunctionTool{Name: "search", Description: strPtr("Search for information"), Parameters: paramsSchema}},
		},
	}
	params := ToChatCompletionRequest(req)
	if len(params.Tools) != 1 {
		t.Fatalf("Expected 1 tool, got %d", len(params.Tools))
	}
}

func TestToChatCompletionRequestWithJSONSchema(t *testing.T) {
	textConfig := json.RawMessage(`{"format":{"type":"json_schema","name":"person","schema":{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}}}`)
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Extract person info")}}},
			},
		},
		Text: textConfig,
	}
	params := ToChatCompletionRequest(req)
	if params.ResponseFormat.OfJSONObject == nil && params.ResponseFormat.OfText == nil {
		t.Error("Expected response format to be set")
	}
}

func TestToChatCompletionRequestWithFunctionCalls(t *testing.T) {
	req := &types.CreateResponseRequest{
		Model: "gpt-4",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Get weather")}}},
				{
					Type: "function_call",
					FunctionCall: &types.InputFunctionCall{
						CallID:    "call_1",
						Name:      "get_weather",
						Arguments: `{"city":"London"}`,
					},
				},
				{
					Type: "function_call_output",
					FunctionCallOutput: &types.InputFunctionCallOutput{
						CallID: "call_1",
						Output: `{"temp":15}`,
					},
				},
			},
		},
	}
	params := ToChatCompletionRequest(req)

	if len(params.Messages) != 3 {
		t.Fatalf("Expected 3 messages, got %d", len(params.Messages))
	}
}

func TestFromChatCompletionResponseTextOnly(t *testing.T) {
	resp := &openai.ChatCompletion{
		ID:      "chatcmpl_123",
		Model:   "gpt-4",
		Choices: []openai.ChatCompletionChoice{
			{
				Message: openai.ChatCompletionMessage{
					Role:    "assistant",
					Content: "Hello, human!",
				},
			},
		},
		Usage: openai.CompletionUsage{
			PromptTokens:     10,
			CompletionTokens: 5,
			TotalTokens:      15,
		},
	}

	result := FromChatCompletionResponse(resp)
	if result == nil {
		t.Fatal("Expected non-nil response")
	}
	if result.Model != "gpt-4" {
		t.Errorf("Expected model gpt-4, got %s", result.Model)
	}

	if len(result.Output) != 1 {
		t.Fatalf("Expected 1 output item, got %d", len(result.Output))
	}
	if result.Output[0].Type != "message" {
		t.Errorf("Expected output type message, got %s", result.Output[0].Type)
	}

	if result.Usage == nil {
		t.Fatal("Expected usage to be set")
	}
	if result.Usage.InputTokens != 10 {
		t.Errorf("Expected input tokens 10, got %d", result.Usage.InputTokens)
	}
}

func TestFromChatCompletionResponseWithToolCalls(t *testing.T) {
	resp := &openai.ChatCompletion{
		ID:    "chatcmpl_123",
		Model: "gpt-4",
		Choices: []openai.ChatCompletionChoice{
			{
				Message: openai.ChatCompletionMessage{
					Role:    "assistant",
					Content: "",
					ToolCalls: []openai.ChatCompletionMessageToolCallUnion{
						{
							ID:   "call_123",
							Type: "function",
							Function: openai.ChatCompletionMessageFunctionToolCallFunction{
								Name:      "get_weather",
								Arguments: `{"city":"London"}`,
							},
						},
					},
				},
			},
		},
		Usage: openai.CompletionUsage{
			PromptTokens:     20,
			CompletionTokens: 10,
			TotalTokens:      30,
		},
	}

	result := FromChatCompletionResponse(resp)
	if result == nil {
		t.Fatal("Expected non-nil response")
	}

	if len(result.Output) != 1 {
		t.Fatalf("Expected 1 output item, got %d", len(result.Output))
	}
	if result.Output[0].Type != "function_call" {
		t.Errorf("Expected output type function_call, got %s", result.Output[0].Type)
	}
}

func TestChatCompatProviderSupports(t *testing.T) {
	provider := NewChatCompatProvider("test-key")
	tests := []struct {
		model    string
		expected bool
	}{
		{"gpt-3.5-turbo", true},
		{"gpt-3.5-turbo-16k", true},
		{"gpt-4", true},
		{"gpt-4-32k", true},
		{"gpt-4-turbo", true},
		{"gpt-4-0613", true},
		{"gpt-4o", false},
		{"gpt-4.1", false},
		{"claude-3-sonnet", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			got := provider.Supports(tt.model)
			if got != tt.expected {
				t.Errorf("Supports(%q) = %v, want %v", tt.model, got, tt.expected)
			}
		})
	}
}

func strPtr(s string) *string {
	return &s
}

func uint64Ptr(u uint64) *uint64 {
	return &u
}

func float64Ptr(f float64) *float64 {
	return &f
}
