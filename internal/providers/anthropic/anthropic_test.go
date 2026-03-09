package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/pandelisz/jalla/internal/types"
)

func TestToAnthropicRequestBasicText(t *testing.T) {
	text := "Hello, Claude!"
	req := &types.CreateResponseRequest{
		Model:           "claude-3-opus-20240229",
		Input:           types.Input{Text: &text},
		MaxOutputTokens: uint64Ptr(1024),
	}
	params := ToAnthropicRequest(req)
	if params.Model != "claude-3-opus-20240229" {
		t.Errorf("Expected model claude-3-opus-20240229, got %s", params.Model)
	}
	if params.MaxTokens != 1024 {
		t.Errorf("Expected max_tokens 1024, got %d", params.MaxTokens)
	}
}

func TestToAnthropicRequestWithMessages(t *testing.T) {
	req := &types.CreateResponseRequest{
		Model: "claude-3-opus-20240229",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello")}}},
				{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("Hi there!")}}},
			},
		},
	}
	params := ToAnthropicRequest(req)
	if len(params.Messages) < 2 {
		t.Errorf("Expected at least 2 messages, got %d", len(params.Messages))
	}
}

func TestToAnthropicRequestWithSystemMessage(t *testing.T) {
	req := &types.CreateResponseRequest{
		Model: "claude-3-opus-20240229",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleSystem, Content: types.MessageContent{Text: strPtr("You are helpful.")}}},
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello")}}},
			},
		},
	}
	params := ToAnthropicRequest(req)
	if len(params.System) == 0 {
		t.Error("Expected system prompt to be extracted")
	}
}

func TestToAnthropicRequestWithTools(t *testing.T) {
	paramsSchema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
	req := &types.CreateResponseRequest{
		Model: "claude-3-opus-20240229",
		Input: types.Input{
			Items: []types.InputItem{
				{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Search for something")}}},
			},
		},
		Tools: []types.Tool{
			{Type: "function", Function: &types.FunctionTool{Name: "search", Description: strPtr("Search for information"), Parameters: paramsSchema}},
		},
	}
	params := ToAnthropicRequest(req)
	if len(params.Tools) != 1 {
		t.Fatalf("Expected 1 tool, got %d", len(params.Tools))
	}
}

func TestFromAnthropicResponseTextOnly(t *testing.T) {
	msg := &anthropic.Message{
		ID:      "msg_12345",
		Model:   "claude-3-opus-20240229",
		Content: []anthropic.ContentBlockUnion{{Type: "text", Text: "Hello, human!"}},
	}
	resp := FromAnthropicResponse(msg)
	if resp == nil {
		t.Fatal("Expected non-nil response")
	}
	if resp.Model != "claude-3-opus-20240229" {
		t.Errorf("Expected model claude-3-opus-20240229, got %s", resp.Model)
	}
}

func TestParseDataURI(t *testing.T) {
	tests := []struct {
		name     string
		uri      string
		wantType string
		wantData string
	}{
		{name: "valid base64 data URI", uri: "data:image/png;base64,iVBORw0KGgo=", wantType: "image/png", wantData: "iVBORw0KGgo="},
		{name: "invalid - not data URI", uri: "https://example.com/image.png", wantType: "", wantData: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, gotData := parseDataURI(tt.uri)
			if gotType != tt.wantType || gotData != tt.wantData {
				t.Errorf("parseDataURI() = (%v, %v), want (%v, %v)", gotType, gotData, tt.wantType, tt.wantData)
			}
		})
	}
}

func TestNormalizeMessageOrder(t *testing.T) {
	tests := []struct {
		name      string
		messages  []anthropic.MessageParam
		wantLen   int
		wantFirst anthropic.MessageParamRole
	}{
		{
			name:      "already alternating starting with user",
			messages:  []anthropic.MessageParam{{Role: anthropic.MessageParamRoleUser}, {Role: anthropic.MessageParamRoleAssistant}, {Role: anthropic.MessageParamRoleUser}},
			wantLen:   3,
			wantFirst: anthropic.MessageParamRoleUser,
		},
		{
			name:      "starts with assistant",
			messages:  []anthropic.MessageParam{{Role: anthropic.MessageParamRoleAssistant}, {Role: anthropic.MessageParamRoleUser}},
			wantLen:   3,
			wantFirst: anthropic.MessageParamRoleUser,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMessageOrder(tt.messages)
			if len(got) != tt.wantLen {
				t.Errorf("normalizeMessageOrder() length = %d, want %d", len(got), tt.wantLen)
			}
			if len(got) > 0 && got[0].Role != tt.wantFirst {
				t.Errorf("normalizeMessageOrder() first role = %v, want %v", got[0].Role, tt.wantFirst)
			}
		})
	}
}

func TestAnthropicProviderSupports(t *testing.T) {
	provider := NewAnthropicProvider("test-key")
	tests := []struct {
		model    string
		expected bool
	}{
		{"claude-3-opus-20240229", true},
		{"gpt-4", false},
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

func TestExtractTextContent(t *testing.T) {
	tests := []struct {
		name     string
		content  types.MessageContent
		expected string
	}{
		{name: "simple text", content: types.MessageContent{Text: strPtr("Hello")}, expected: "Hello"},
		{name: "empty content", content: types.MessageContent{}, expected: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractTextContent(tt.content)
			if got != tt.expected {
				t.Errorf("extractTextContent() = %v, want %v", got, tt.expected)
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
