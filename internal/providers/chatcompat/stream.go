package chatcompat

import (
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// NewChatCompatResponseStream creates a new chatCompatResponseStream.
func NewChatCompatResponseStream(stream *ssestream.Stream[openai.ChatCompletionChunk], model string) providers.ResponseStream {
	return &chatCompatResponseStream{
		stream:         stream,
		model:          model,
		toolCalls:      make(map[int64]chatCompatToolCallState),
		toolCallsAdded: make(map[int64]bool),
	}
}

// chatCompatResponseStream implements providers.ResponseStream for Chat Completions.
type chatCompatResponseStream struct {
	stream *ssestream.Stream[openai.ChatCompletionChunk]
	closed bool
	model  string

	responseID     string
	createdAt      float64
	messageID      string
	textOpen       bool
	textAccum      string
	toolCalls      map[int64]chatCompatToolCallState
	toolCallsAdded map[int64]bool
	usage          *types.Usage
	seq            int64
}

// chatCompatToolCallState tracks the state of a tool call being built.
type chatCompatToolCallState struct {
	ID        string
	CallID    string
	Name      string
	Arguments string
}

// Recv receives the next event from the stream, processing ChatCompletionChunk
// and converting it to jalla ResponseStreamEvent format.
func (s *chatCompatResponseStream) Recv() (*types.ResponseStreamEvent, error) {
	if s.closed {
		return nil, errors.New("stream is closed")
	}

	if !s.stream.Next() {
		if err := s.stream.Err(); err != nil {
			return nil, err
		}

		if s.textOpen || len(s.toolCalls) > 0 {
			return s.emitCompletionEvent()
		}

		return nil, io.EOF
	}

	chunk := s.stream.Current()

	if s.responseID == "" {
		s.responseID = chunk.ID
		if s.responseID == "" {
			s.responseID = generateOutputID("resp_")
		}
		s.createdAt = float64(time.Now().Unix())
		s.messageID = generateOutputID("msg_")
		s.toolCalls = make(map[int64]chatCompatToolCallState)
		s.toolCallsAdded = make(map[int64]bool)
		s.seq = 0

		return s.emitCreatedEvent()
	}

	// Check for usage in final chunk - use a bool to check if it has data
	if chunk.Usage.TotalTokens > 0 {
		s.usage = &types.Usage{
			InputTokens:  uint64(chunk.Usage.PromptTokens),
			OutputTokens: uint64(chunk.Usage.CompletionTokens),
			TotalTokens:  uint64(chunk.Usage.TotalTokens),
		}
		if chunk.Usage.PromptTokensDetails.CachedTokens > 0 {
			s.usage.CacheReadInputTokens = uint64(chunk.Usage.PromptTokensDetails.CachedTokens)
		}
	}

	if len(chunk.Choices) == 0 {
		return nil, errors.New("no choices in chunk")
	}

	choice := chunk.Choices[0]
	delta := choice.Delta

	if choice.FinishReason != "" {
		return s.emitCompletionEvent()
	}

	if delta.Content != "" {
		if !s.textOpen {
			s.textOpen = true
			return s.emitMessageAddedEvent()
		}

		s.textAccum += delta.Content
		s.seq++
		data, _ := json.Marshal(map[string]interface{}{
			"type":            "response.output_text.delta",
			"sequence_number": s.seq,
			"item_id":         s.messageID,
			"output_index":    0,
			"content_index":   0,
			"delta":           delta.Content,
		})
		return &types.ResponseStreamEvent{
			Type:  "response.output_text.delta",
			Delta: data,
		}, nil
	}

	for _, tc := range delta.ToolCalls {
		idx := tc.Index

		state, exists := s.toolCalls[idx]
		if !exists {
			state = chatCompatToolCallState{
				ID: generateOutputID("fc_"),
			}
		}

		if tc.ID != "" {
			state.CallID = tc.ID
		}
		if tc.Function.Name != "" {
			state.Name = tc.Function.Name
		}
		if tc.Function.Arguments != "" {
			state.Arguments += tc.Function.Arguments
		}

		s.toolCalls[idx] = state

		if !s.toolCallsAdded[idx] && state.Name != "" && state.CallID != "" {
			s.toolCallsAdded[idx] = true
			return s.emitToolCallAddedEvent(int(idx), state)
		}

		if tc.Function.Arguments != "" {
			s.seq++
			data, _ := json.Marshal(map[string]interface{}{
				"type":            "response.function_call_arguments.delta",
				"sequence_number": s.seq,
				"item_id":         state.ID,
				"output_index":    idx + 1,
				"call_id":         state.CallID,
				"delta":           tc.Function.Arguments,
			})
			return &types.ResponseStreamEvent{
				Type:  "response.function_call_arguments.delta",
				Delta: data,
			}, nil
		}
	}

	s.seq++
	data, _ := json.Marshal(map[string]interface{}{
		"type":            "response.in_progress",
		"sequence_number": s.seq,
		"response": map[string]interface{}{
			"id":         s.responseID,
			"object":     "response",
			"created_at": s.createdAt,
			"status":     "in_progress",
			"model":      s.model,
		},
	})
	return &types.ResponseStreamEvent{
		Type:  "response.in_progress",
		Delta: data,
	}, nil
}

// emitCreatedEvent emits the response.created event.
func (s *chatCompatResponseStream) emitCreatedEvent() (*types.ResponseStreamEvent, error) {
	s.seq++
	resp := &types.Response{
		ID:        s.responseID,
		Object:    "response",
		CreatedAt: s.createdAt,
		Model:     s.model,
		Status:    types.ResponseStatusInProgress,
		Output:    []types.OutputItem{},
	}
	data, _ := json.Marshal(map[string]interface{}{
		"type":            "response.created",
		"sequence_number": s.seq,
		"response":        resp,
	})
	return &types.ResponseStreamEvent{
		Type:     "response.created",
		Response: resp,
		Delta:    data,
	}, nil
}

// emitMessageAddedEvent emits the response.output_item.added event for a message.
func (s *chatCompatResponseStream) emitMessageAddedEvent() (*types.ResponseStreamEvent, error) {
	s.seq++
	item := types.OutputItem{
		Type: "message",
		Message: &types.OutputMessage{
			ID:     s.messageID,
			Role:   "assistant",
			Status: "in_progress",
			Content: []types.OutputContent{
				{
					Type: "output_text",
					OutputText: &types.OutputText{
						Text:        "",
						Annotations: []json.RawMessage{},
					},
				},
			},
		},
	}
	data, _ := json.Marshal(map[string]interface{}{
		"type":            "response.output_item.added",
		"sequence_number": s.seq,
		"output_index":    0,
		"item":            item,
	})
	return &types.ResponseStreamEvent{
		Type:  "response.output_item.added",
		Delta: data,
	}, nil
}

// emitToolCallAddedEvent emits the response.output_item.added event for a tool call.
func (s *chatCompatResponseStream) emitToolCallAddedEvent(idx int, state chatCompatToolCallState) (*types.ResponseStreamEvent, error) {
	s.seq++
	item := types.OutputItem{
		Type: "function_call",
		FunctionCall: &types.OutputFunctionCall{
			ID:        state.ID,
			CallID:    state.CallID,
			Name:      state.Name,
			Arguments: state.Arguments,
			Status:    "in_progress",
		},
	}
	data, _ := json.Marshal(map[string]interface{}{
		"type":            "response.output_item.added",
		"sequence_number": s.seq,
		"output_index":    idx + 1,
		"item":            item,
	})
	return &types.ResponseStreamEvent{
		Type:  "response.output_item.added",
		Delta: data,
	}, nil
}

// emitCompletionEvent emits the final response.completed event.
func (s *chatCompatResponseStream) emitCompletionEvent() (*types.ResponseStreamEvent, error) {
	s.seq++

	var output []types.OutputItem
	if s.textOpen {
		output = append(output, types.OutputItem{
			Type: "message",
			Message: &types.OutputMessage{
				ID:     s.messageID,
				Role:   "assistant",
				Status: "completed",
				Content: []types.OutputContent{
					{
						Type: "output_text",
						OutputText: &types.OutputText{
							Text:        s.textAccum,
							Annotations: []json.RawMessage{},
						},
					},
				},
			},
		})
	}

	for i := int64(0); i < int64(len(s.toolCalls)); i++ {
		if state, ok := s.toolCalls[i]; ok {
			output = append(output, types.OutputItem{
				Type: "function_call",
				FunctionCall: &types.OutputFunctionCall{
					ID:        state.ID,
					CallID:    state.CallID,
					Name:      state.Name,
					Arguments: state.Arguments,
					Status:    "completed",
				},
			})
		}
	}

	resp := &types.Response{
		ID:        s.responseID,
		Object:    "response",
		CreatedAt: s.createdAt,
		Model:     s.model,
		Status:    types.ResponseStatusCompleted,
		Output:    output,
		Usage:     s.usage,
	}

	data, _ := json.Marshal(map[string]interface{}{
		"type":            "response.completed",
		"sequence_number": s.seq,
		"response":        resp,
	})

	return &types.ResponseStreamEvent{
		Type:     "response.completed",
		Response: resp,
		Delta:    data,
		Done:     true,
	}, nil
}

// Close releases resources associated with the stream.
func (s *chatCompatResponseStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	s.stream.Close()
	return nil
}
