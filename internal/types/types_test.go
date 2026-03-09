package types

import (
	"encoding/json"
	"testing"
)

func TestCreateResponseRequestMarshalUnmarshal(t *testing.T) {
	model := "gpt-4"
	user := "test-user"
	instructions := "You are a helpful assistant"
	temp := 0.7
	maxTokens := uint64(100)

	req := CreateResponseRequest{
		Model:           model,
		Input:           Input{Text: &user},
		User:            &user,
		Instructions:    &instructions,
		Temperature:     &temp,
		MaxOutputTokens: &maxTokens,
	}

	// Marshal to JSON
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Unmarshal back
	var req2 CreateResponseRequest
	if err := json.Unmarshal(data, &req2); err != nil {
		t.Fatalf("Failed to unmarshal request: %v", err)
	}

	if req2.Model != model {
		t.Errorf("Model mismatch: got %s, want %s", req2.Model, model)
	}
	if req2.User == nil || *req2.User != user {
		t.Errorf("User mismatch: got %v, want %s", req2.User, user)
	}
	if req2.Temperature == nil || *req2.Temperature != temp {
		t.Errorf("Temperature mismatch: got %v, want %f", req2.Temperature, temp)
	}
}

func TestInputUnmarshal(t *testing.T) {
	// Test string input
	var input1 Input
	if err := json.Unmarshal([]byte(`"hello world"`), &input1); err != nil {
		t.Fatalf("Failed to unmarshal string input: %v", err)
	}
	if input1.Text == nil || *input1.Text != "hello world" {
		t.Errorf("String input mismatch: got %v", input1.Text)
	}

	// Test array of items
	var input2 Input
	if err := json.Unmarshal([]byte(`[{"type":"message","role":"user","content":"test"}]`), &input2); err != nil {
		t.Fatalf("Failed to unmarshal items input: %v", err)
	}
	if len(input2.Items) != 1 {
		t.Errorf("Items length mismatch: got %d, want 1", len(input2.Items))
	}

	// Test AsItemsLossy
	items := input2.AsItemsLossy()
	if len(items) != 1 {
		t.Errorf("AsItemsLossy length mismatch: got %d, want 1", len(items))
	}
	if items[0].Type != "message" {
		t.Errorf("Item type mismatch: got %s, want message", items[0].Type)
	}
}

func TestResponse(t *testing.T) {
	resp := NewResponse("gpt-4")
	if resp.Object != "response" {
		t.Errorf("Object mismatch: got %s, want response", resp.Object)
	}
	if resp.Status != ResponseStatusCompleted {
		t.Errorf("Status mismatch: got %s, want completed", resp.Status)
	}

	// Test marshaling
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Failed to marshal response: %v", err)
	}

	var resp2 Response
	if err := json.Unmarshal(data, &resp2); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if resp2.Model != resp.Model {
		t.Errorf("Model mismatch: got %s, want %s", resp2.Model, resp.Model)
	}
}

func TestOutputMessage(t *testing.T) {
	msg := NewOutputMessage("Hello, world!")
	if msg.Role != "assistant" {
		t.Errorf("Role mismatch: got %s, want assistant", msg.Role)
	}
	if len(msg.Content) != 1 {
		t.Errorf("Content length mismatch: got %d, want 1", len(msg.Content))
	}
	if msg.Content[0].Type != "output_text" {
		t.Errorf("Content type mismatch: got %s, want output_text", msg.Content[0].Type)
	}
}

func TestTools(t *testing.T) {
	// Test function tool
	tool := Tool{
		Type: "function",
		Function: &FunctionTool{
			Name:        "get_weather",
			Description: strPtr("Get weather for a location"),
			Parameters:  json.RawMessage(`{"type":"object"}`),
		},
	}

	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("Failed to marshal tool: %v", err)
	}

	var tool2 Tool
	if err := json.Unmarshal(data, &tool2); err != nil {
		t.Fatalf("Failed to unmarshal tool: %v", err)
	}

	if tool2.Type != "function" {
		t.Errorf("Tool type mismatch: got %s, want function", tool2.Type)
	}
	if tool2.Function == nil || tool2.Function.Name != "get_weather" {
		t.Errorf("Function name mismatch")
	}

	// Test web search tool
	webTool := Tool{Type: "web_search_preview", WebSearch: &WebSearchTool{}}
	data2, err := json.Marshal(webTool)
	if err != nil {
		t.Fatalf("Failed to marshal web search tool: %v", err)
	}
	if string(data2) != `{"type":"web_search_preview"}` {
		t.Errorf("Web search tool JSON mismatch: %s", string(data2))
	}
}

func TestUsage(t *testing.T) {
	usage := Usage{
		InputTokens:              100,
		OutputTokens:             50,
		TotalTokens:              150,
		CacheReadInputTokens:     20,
		CacheCreationInputTokens: 10,
	}

	data, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("Failed to marshal usage: %v", err)
	}

	var usage2 Usage
	if err := json.Unmarshal(data, &usage2); err != nil {
		t.Fatalf("Failed to unmarshal usage: %v", err)
	}

	if usage2.InputTokens != 100 {
		t.Errorf("InputTokens mismatch: got %d, want 100", usage2.InputTokens)
	}
	if usage2.CacheReadInputTokens != 20 {
		t.Errorf("CacheReadInputTokens mismatch: got %d, want 20", usage2.CacheReadInputTokens)
	}
}

func strPtr(s string) *string {
	return &s
}
