package types

import (
	"encoding/json"
)

// CreateResponseRequest represents a request to create a response
type CreateResponseRequest struct {
	Model                string          `json:"model"`
	Input                Input           `json:"input"`
	User                 *string         `json:"user,omitempty"`
	PromptCacheKey       *string         `json:"prompt_cache_key,omitempty"`
	PromptCacheRetention *string         `json:"prompt_cache_retention,omitempty"`
	Instructions         *string         `json:"instructions,omitempty"`
	MaxOutputTokens      *uint64         `json:"max_output_tokens,omitempty"`
	Temperature          *float64        `json:"temperature,omitempty"`
	TopP                 *float64        `json:"top_p,omitempty"`
	Tools                []Tool          `json:"tools,omitempty"`
	ToolChoice           json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls    *bool           `json:"parallel_tool_calls,omitempty"`
	Stream               *bool           `json:"stream,omitempty"`
	Metadata             json.RawMessage `json:"metadata,omitempty"`
	Store                *bool           `json:"store,omitempty"`
	PreviousResponseID   *string         `json:"previous_response_id,omitempty"`
	Reasoning            json.RawMessage `json:"reasoning,omitempty"`
	Include              []string        `json:"include,omitempty"`
	Text                 json.RawMessage `json:"text,omitempty"`
}

// Input represents the input to a response request which can be:
// - string (text input)
// - []InputItem (structured items)
// - []any (raw items)
type Input struct {
	Text      *string
	Items     []InputItem
	RawItems  []json.RawMessage
	RawValue  json.RawMessage
}

// UnmarshalJSON implements custom JSON unmarshaling for Input
func (i *Input) UnmarshalJSON(data []byte) error {
	// Try string first
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		i.Text = &text
		return nil
	}

	// Try []InputItem
	var items []InputItem
	if err := json.Unmarshal(data, &items); err == nil {
		i.Items = items
		return nil
	}

	// Try []any (raw items)
	var rawItems []json.RawMessage
	if err := json.Unmarshal(data, &rawItems); err == nil {
		i.RawItems = rawItems
		return nil
	}

	// Fall back to raw value
	i.RawValue = data
	return nil
}

// MarshalJSON implements custom JSON marshaling for Input
func (i Input) MarshalJSON() ([]byte, error) {
	if i.Text != nil {
		return json.Marshal(*i.Text)
	}
	if len(i.Items) > 0 {
		return json.Marshal(i.Items)
	}
	if len(i.RawItems) > 0 {
		return json.Marshal(i.RawItems)
	}
	return json.Marshal(i.RawValue)
}

// AsItemsLossy converts Input to a slice of InputItems, lossily if necessary
func (i *Input) AsItemsLossy() []InputItem {
	if len(i.Items) > 0 {
		return i.Items
	}
	if len(i.RawItems) > 0 {
		var result []InputItem
		for _, raw := range i.RawItems {
			if item := parseRawInputItem(raw); item != nil {
				result = append(result, *item)
			}
		}
		return result
	}
	if i.RawValue != nil {
		if item := parseRawInputItem(i.RawValue); item != nil {
			return []InputItem{*item}
		}
	}
	if i.Text != nil {
		return []InputItem{
			{
				Type: "message",
				Message: &InputMessage{
					Role:    RoleUser,
					Content: MessageContent{Text: i.Text},
				},
			},
		}
	}
	return nil
}

func parseRawInputItem(value json.RawMessage) *InputItem {
	var aux struct {
		Type string `json:"type"`
	}
	json.Unmarshal(value, &aux)

	switch aux.Type {
	case "", "message":
		return parseInputMessage(value)
	case "reasoning":
		return parseInputReasoning(value)
	case "function_call":
		return parseInputFunctionCall(value)
	case "function_call_output":
		return parseInputFunctionCallOutput(value)
	default:
		return nil
	}
}

func parseInputMessage(value json.RawMessage) *InputItem {
	var aux struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Phase   *string         `json:"phase,omitempty"`
	}
	if err := json.Unmarshal(value, &aux); err != nil {
		return nil
	}

	role := RoleUser
	switch aux.Role {
	case "assistant":
		role = RoleAssistant
	case "system":
		role = RoleSystem
	case "developer":
		role = RoleDeveloper
	}

	content := parseMessageContent(aux.Content)

	return &InputItem{
		Type: "message",
		Message: &InputMessage{
			Role:    role,
			Content: content,
			Phase:   aux.Phase,
		},
	}
}

func parseMessageContent(value json.RawMessage) MessageContent {
	// Try string first
	var text string
	if err := json.Unmarshal(value, &text); err == nil {
		return MessageContent{Text: &text}
	}

	// Try array of ContentPart
	var parts []ContentPart
	if err := json.Unmarshal(value, &parts); err == nil {
		return MessageContent{Parts: parts}
	}

	// Fall back to raw
	return MessageContent{Raw: value}
}

func parseInputReasoning(value json.RawMessage) *InputItem {
	var aux struct {
		ID               string          `json:"id"`
		Summary          []SummaryText   `json:"summary,omitempty"`
		EncryptedContent json.RawMessage `json:"encrypted_content,omitempty"`
	}
	if err := json.Unmarshal(value, &aux); err != nil {
		return nil
	}

	var encryptedContent *string
	if aux.EncryptedContent != nil {
		// Try to unmarshal as string
		var s string
		if err := json.Unmarshal(aux.EncryptedContent, &s); err == nil {
			encryptedContent = &s
		} else {
			// Store as stringified JSON
			s = string(aux.EncryptedContent)
			encryptedContent = &s
		}
	}

	return &InputItem{
		Type: "reasoning",
		Reasoning: &InputReasoning{
			ID:               aux.ID,
			Summary:          aux.Summary,
			EncryptedContent: encryptedContent,
		},
	}
}

func parseInputFunctionCall(value json.RawMessage) *InputItem {
	var aux struct {
		CallID           string `json:"call_id"`
		Name             string `json:"name"`
		Arguments        string `json:"arguments"`
		ThoughtSignature string `json:"thought_signature,omitempty"`
	}
	if err := json.Unmarshal(value, &aux); err != nil {
		return nil
	}

	return &InputItem{
		Type: "function_call",
		FunctionCall: &InputFunctionCall{
			CallID:           aux.CallID,
			Name:             aux.Name,
			Arguments:        aux.Arguments,
			ThoughtSignature: stringPtr(aux.ThoughtSignature),
		},
	}
}

func parseInputFunctionCallOutput(value json.RawMessage) *InputItem {
	var aux struct {
		CallID string          `json:"call_id"`
		Output json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(value, &aux); err != nil {
		return nil
	}

	// Output can be string or any JSON
	var outputStr string
	if err := json.Unmarshal(aux.Output, &outputStr); err != nil {
		outputStr = string(aux.Output)
	}

	return &InputItem{
		Type: "function_call_output",
		FunctionCallOutput: &InputFunctionCallOutput{
			CallID: aux.CallID,
			Output: outputStr,
		},
	}
}

func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// InputItem represents a single input item with a type discriminator
type InputItem struct {
	Type               string                    `json:"type"`
	Message            *InputMessage             `json:"-"`
	FunctionCall       *InputFunctionCall        `json:"-"`
	FunctionCallOutput *InputFunctionCallOutput  `json:"-"`
	Reasoning          *InputReasoning           `json:"-"`
}

// MarshalJSON implements custom JSON marshaling for InputItem
func (i InputItem) MarshalJSON() ([]byte, error) {
	switch i.Type {
	case "message":
		if i.Message != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputMessage
			}{
				Type:          "message",
				InputMessage: i.Message,
			})
		}
	case "function_call":
		if i.FunctionCall != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputFunctionCall
			}{
				Type:             "function_call",
				InputFunctionCall: i.FunctionCall,
			})
		}
	case "function_call_output":
		if i.FunctionCallOutput != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputFunctionCallOutput
			}{
				Type:                   "function_call_output",
				InputFunctionCallOutput: i.FunctionCallOutput,
			})
		}
	case "reasoning":
		if i.Reasoning != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputReasoning
			}{
				Type:           "reasoning",
				InputReasoning: i.Reasoning,
			})
		}
	}
	return json.Marshal(map[string]string{"type": i.Type})
}

// InputMessage represents a message input item
type InputMessage struct {
	Role    Role           `json:"role"`
	Content MessageContent `json:"content"`
	Phase   *string        `json:"phase,omitempty"`
}

// Role represents the role of a message sender
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
	RoleDeveloper Role = "developer"
)

// MessageContent represents message content which can be text or parts
type MessageContent struct {
	Text  *string
	Parts []ContentPart
	Raw   json.RawMessage
}

// UnmarshalJSON implements custom JSON unmarshaling for MessageContent
func (m *MessageContent) UnmarshalJSON(data []byte) error {
	// Try string first
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		m.Text = &text
		return nil
	}

	// Try array of ContentPart
	var parts []ContentPart
	if err := json.Unmarshal(data, &parts); err == nil {
		m.Parts = parts
		return nil
	}

	// Fall back to raw
	m.Raw = data
	return nil
}

// MarshalJSON implements custom JSON marshaling for MessageContent
func (m MessageContent) MarshalJSON() ([]byte, error) {
	if m.Text != nil {
		return json.Marshal(*m.Text)
	}
	if len(m.Parts) > 0 {
		return json.Marshal(m.Parts)
	}
	return json.Marshal(m.Raw)
}

// AsText flattens content into a single string
func (m MessageContent) AsText() string {
	if m.Text != nil {
		return *m.Text
	}
	var parts []string
	for _, part := range m.Parts {
		if part.InputText != nil {
			parts = append(parts, part.InputText.Text)
		}
	}
	return ""
}

// ContentPart represents a part of message content
type ContentPart struct {
	Type       string      `json:"type"`
	InputText  *InputText  `json:"-"`
	InputImage *InputImage `json:"-"`
}

// UnmarshalJSON implements custom JSON unmarshaling for ContentPart
func (c *ContentPart) UnmarshalJSON(data []byte) error {
	var aux struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	c.Type = aux.Type

	switch aux.Type {
	case "input_text":
		var text InputText
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		c.InputText = &text
	case "input_image":
		var img InputImage
		if err := json.Unmarshal(data, &img); err != nil {
			return err
		}
		c.InputImage = &img
	}
	return nil
}

// MarshalJSON implements custom JSON marshaling for ContentPart
func (c ContentPart) MarshalJSON() ([]byte, error) {
	switch c.Type {
	case "input_text":
		if c.InputText != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputText
			}{
				Type:      "input_text",
				InputText: c.InputText,
			})
		}
	case "input_image":
		if c.InputImage != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*InputImage
			}{
				Type:       "input_image",
				InputImage: c.InputImage,
			})
		}
	}
	return json.Marshal(map[string]string{"type": c.Type})
}

// InputText represents text input content
type InputText struct {
	Text string `json:"text"`
}

// InputImage represents image input content
type InputImage struct {
	ImageURL *string `json:"image_url,omitempty"`
	Detail   *string `json:"detail,omitempty"`
}

// InputFunctionCall represents a function call input item
type InputFunctionCall struct {
	CallID           string  `json:"call_id"`
	Name             string  `json:"name"`
	Arguments        string  `json:"arguments"`
	ThoughtSignature *string `json:"thought_signature,omitempty"`
}

// InputFunctionCallOutput represents a function call output input item
type InputFunctionCallOutput struct {
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

// InputReasoning represents a reasoning input item
type InputReasoning struct {
	ID               string          `json:"id,omitempty"`
	Summary          []SummaryText   `json:"summary,omitempty"`
	EncryptedContent *string         `json:"encrypted_content,omitempty"`
}

// SummaryText represents a summary text item
type SummaryText struct {
	Text string `json:"text"`
	Kind string `json:"type"`
}
