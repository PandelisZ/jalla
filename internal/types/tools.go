package types

import (
	"encoding/json"
)

// Tool represents a tool definition with a type discriminator
type Tool struct {
	Type       string       `json:"type"`
	Function   *FunctionTool `json:"-"`
	Custom     *CustomTool   `json:"-"`
	WebSearch  *WebSearchTool `json:"-"`
}

// UnmarshalJSON implements custom JSON unmarshaling for Tool
func (t *Tool) UnmarshalJSON(data []byte) error {
	var aux struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	t.Type = aux.Type

	switch aux.Type {
	case "function":
		var fn FunctionTool
		if err := json.Unmarshal(data, &fn); err != nil {
			return err
		}
		t.Function = &fn
	case "custom":
		var ct CustomTool
		if err := json.Unmarshal(data, &ct); err != nil {
			return err
		}
		t.Custom = &ct
	case "web_search_preview":
		t.WebSearch = &WebSearchTool{}
	}
	return nil
}

// MarshalJSON implements custom JSON marshaling for Tool
func (t Tool) MarshalJSON() ([]byte, error) {
	switch t.Type {
	case "function":
		if t.Function != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*FunctionTool
			}{
				Type:         "function",
				FunctionTool: t.Function,
			})
		}
	case "custom":
		if t.Custom != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*CustomTool
			}{
				Type:       "custom",
				CustomTool: t.Custom,
			})
		}
	case "web_search_preview":
		return json.Marshal(map[string]string{"type": "web_search_preview"})
	}
	return json.Marshal(map[string]string{"type": t.Type})
}

// FunctionTool represents a function tool definition
type FunctionTool struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

// CustomTool represents a custom tool definition
type CustomTool struct {
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Format      json.RawMessage `json:"format"`
}

// WebSearchTool represents a web search tool (empty struct)
type WebSearchTool struct{}
