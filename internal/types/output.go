package types

import (
	"encoding/json"

	"github.com/google/uuid"
)

// generateID generates a simple UUID without dashes
func generateID() string {
	return uuid.Must(uuid.NewRandom()).String()
}

// OutputItem represents an output item with a type discriminator
type OutputItem struct {
	Type          string               `json:"type"`
	Message       *OutputMessage       `json:"-"`
	FunctionCall  *OutputFunctionCall  `json:"-"`
	Reasoning     *OutputReasoning     `json:"-"`
}

// UnmarshalJSON implements custom JSON unmarshaling for OutputItem
func (o *OutputItem) UnmarshalJSON(data []byte) error {
	var aux struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	o.Type = aux.Type

	switch aux.Type {
	case "message":
		var msg OutputMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			return err
		}
		o.Message = &msg
	case "function_call":
		var fc OutputFunctionCall
		if err := json.Unmarshal(data, &fc); err != nil {
			return err
		}
		o.FunctionCall = &fc
	case "reasoning":
		var r OutputReasoning
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		o.Reasoning = &r
	}
	return nil
}

// MarshalJSON implements custom JSON marshaling for OutputItem
func (o OutputItem) MarshalJSON() ([]byte, error) {
	switch o.Type {
	case "message":
		if o.Message != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*OutputMessage
			}{
				Type:          "message",
				OutputMessage: o.Message,
			})
		}
	case "function_call":
		if o.FunctionCall != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*OutputFunctionCall
			}{
				Type:              "function_call",
				OutputFunctionCall: o.FunctionCall,
			})
		}
	case "reasoning":
		if o.Reasoning != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*OutputReasoning
			}{
				Type:           "reasoning",
				OutputReasoning: o.Reasoning,
			})
		}
	}
	return json.Marshal(map[string]string{"type": o.Type})
}

// OutputMessage represents a message output item
type OutputMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"` // always "assistant"
	Content []OutputContent `json:"content"`
	Status  string          `json:"status"`
}

// NewOutputMessage creates a new OutputMessage with text content
func NewOutputMessage(text string) *OutputMessage {
	return &OutputMessage{
		ID:   "msg_" + generateID(),
		Role: "assistant",
		Content: []OutputContent{
			{
				Type: "output_text",
				OutputText: &OutputText{
					Text:        text,
					Annotations: []json.RawMessage{},
				},
			},
		},
		Status: "completed",
	}
}

// OutputContent represents content in an output message
type OutputContent struct {
	Type       string      `json:"type"`
	OutputText *OutputText `json:"-"`
	Refusal    *Refusal    `json:"-"`
}

// UnmarshalJSON implements custom JSON unmarshaling for OutputContent
func (o *OutputContent) UnmarshalJSON(data []byte) error {
	var aux struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	o.Type = aux.Type

	switch aux.Type {
	case "output_text":
		var text OutputText
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		o.OutputText = &text
	case "refusal":
		var refusal Refusal
		if err := json.Unmarshal(data, &refusal); err != nil {
			return err
		}
		o.Refusal = &refusal
	}
	return nil
}

// MarshalJSON implements custom JSON marshaling for OutputContent
func (o OutputContent) MarshalJSON() ([]byte, error) {
	switch o.Type {
	case "output_text":
		if o.OutputText != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*OutputText
			}{
				Type:       "output_text",
				OutputText: o.OutputText,
			})
		}
	case "refusal":
		if o.Refusal != nil {
			return json.Marshal(struct {
				Type string `json:"type"`
				*Refusal
			}{
				Type:    "refusal",
				Refusal: o.Refusal,
			})
		}
	}
	return json.Marshal(map[string]string{"type": o.Type})
}

// OutputText represents text output content
type OutputText struct {
	Text        string            `json:"text"`
	Annotations []json.RawMessage `json:"annotations"`
}

// Refusal represents a refusal output content
type Refusal struct {
	Refusal string `json:"refusal"`
}

// OutputFunctionCall represents a function call output item
type OutputFunctionCall struct {
	ID               string  `json:"id"`
	CallID           string  `json:"call_id"`
	Name             string  `json:"name"`
	Arguments        string  `json:"arguments"`
	ThoughtSignature *string `json:"thought_signature,omitempty"`
	Status           string  `json:"status"`
}

// NewOutputFunctionCall creates a new OutputFunctionCall
func NewOutputFunctionCall(name, arguments string) *OutputFunctionCall {
	id := "fc_" + generateID()
	return &OutputFunctionCall{
		ID:        id,
		CallID:    id,
		Name:      name,
		Arguments: arguments,
		Status:    "completed",
	}
}

// OutputReasoning represents a reasoning output item
type OutputReasoning struct {
	ID      string        `json:"id"`
	Summary []SummaryText `json:"summary,omitempty"`
}
