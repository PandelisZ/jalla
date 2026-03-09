package types

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Response represents an API response
type Response struct {
	ID        string          `json:"id"`
	Object    string          `json:"object"`   // always "response"
	CreatedAt float64         `json:"created_at"` // unix epoch seconds
	Model     string          `json:"model"`
	Status    ResponseStatus  `json:"status"`
	Output    []OutputItem    `json:"output"`
	Error     *ResponseError  `json:"error,omitempty"`
	Usage     *Usage          `json:"usage,omitempty"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
}

// NewResponse creates a new Response with default values
func NewResponse(model string) *Response {
	return &Response{
		ID:        "resp_" + uuid.Must(uuid.NewRandom()).String(),
		Object:    "response",
		CreatedAt: float64(time.Now().Unix()),
		Model:     model,
		Status:    ResponseStatusCompleted,
		Output:    []OutputItem{},
	}
}

// ResponseStreamEvent represents a single event from a streaming response.
type ResponseStreamEvent struct {
	Type     string          `json:"type"`
	Response *Response       `json:"response,omitempty"`
	Delta    json.RawMessage `json:"delta,omitempty"`
	Done     bool            `json:"done,omitempty"`
}

// FailedResponse creates a failed Response.
func FailedResponse(model, code, message string) *Response {
	r := NewResponse(model)
	r.Status = ResponseStatusFailed
	r.Error = &ResponseError{
		Code:    code,
		Message: message,
	}
	return r
}

// ResponseStatus represents the status of a response
type ResponseStatus string

const (
	ResponseStatusCompleted  ResponseStatus = "completed"
	ResponseStatusFailed     ResponseStatus = "failed"
	ResponseStatusInProgress ResponseStatus = "in_progress"
	ResponseStatusIncomplete ResponseStatus = "incomplete"
)

// ResponseError represents an error in a response
type ResponseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
