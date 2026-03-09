// Package anthropic implements the Anthropic provider for jalla.
package anthropic

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/google/uuid"
	"github.com/pandelisz/jalla/internal/types"
)

// FromAnthropicStreamEvent converts an Anthropic MessageStreamEvent to jalla types.ResponseStreamEvent.
func FromAnthropicStreamEvent(event anthropic.MessageStreamEventUnion) (*types.ResponseStreamEvent, error) {
	result := &types.ResponseStreamEvent{
		Type: "response.output_text.delta",
	}

	switch e := event.AsAny().(type) {
	case anthropic.MessageStartEvent:
		result.Type = "response.created"
		result.Response = createStreamResponse(e.Message, false)
		return result, nil

	case anthropic.ContentBlockStartEvent:
		return handleContentBlockStart(e)

	case anthropic.ContentBlockDeltaEvent:
		return handleContentBlockDelta(e)

	case anthropic.ContentBlockStopEvent:
		result.Type = "response.output_item.done"
		return result, nil

	case anthropic.MessageDeltaEvent:
		return handleMessageDelta(e)

	case anthropic.MessageStopEvent:
		result.Type = "response.completed"
		result.Done = true
		return result, nil

	default:
		result.Type = "response.in_progress"
		return result, nil
	}
}

func handleContentBlockStart(event anthropic.ContentBlockStartEvent) (*types.ResponseStreamEvent, error) {
	result := &types.ResponseStreamEvent{Type: "response.output_item.added"}

	switch block := event.ContentBlock.AsAny().(type) {
	case anthropic.TextBlock:
		item := types.OutputItem{
			Type: "message",
			Message: &types.OutputMessage{
				ID:      generateStreamID("msg_"),
				Role:    "assistant",
				Content: []types.OutputContent{},
				Status:  "in_progress",
			},
		}
		data, _ := json.Marshal(item)
		result.Delta = data

	case anthropic.ThinkingBlock:
		item := types.OutputItem{
			Type: "reasoning",
			Reasoning: &types.OutputReasoning{
				ID:      generateStreamID("rs_"),
				Summary: []types.SummaryText{},
			},
		}
		data, _ := json.Marshal(item)
		result.Delta = data

	case anthropic.ToolUseBlock:
		item := types.OutputItem{
			Type: "function_call",
			FunctionCall: &types.OutputFunctionCall{
				ID:        generateStreamID("fc_"),
				CallID:    block.ID,
				Name:      block.Name,
				Arguments: "{}",
				Status:    "in_progress",
			},
		}
		data, _ := json.Marshal(item)
		result.Delta = data
	}

	return result, nil
}

func handleContentBlockDelta(event anthropic.ContentBlockDeltaEvent) (*types.ResponseStreamEvent, error) {
	result := &types.ResponseStreamEvent{}

	switch delta := event.Delta.AsAny().(type) {
	case anthropic.TextDelta:
		result.Type = "response.output_text.delta"
		result.Delta = json.RawMessage(fmt.Sprintf(`{"text":%q}`, delta.Text))

	case anthropic.ThinkingDelta:
		result.Type = "response.reasoning_summary_text.delta"
		data, _ := json.Marshal(map[string]string{"text": delta.Thinking})
		result.Delta = data

	case anthropic.SignatureDelta:
		result.Type = "response.reasoning_summary_text.delta"
		result.Delta = json.RawMessage(`{"type":"signature_delta"}`)

	case anthropic.InputJSONDelta:
		result.Type = "response.function_call_arguments.delta"
		data, _ := json.Marshal(map[string]string{"arguments": delta.PartialJSON})
		result.Delta = data
	}

	return result, nil
}

func handleMessageDelta(event anthropic.MessageDeltaEvent) (*types.ResponseStreamEvent, error) {
	result := &types.ResponseStreamEvent{Type: "response.in_progress"}
	if event.Usage.OutputTokens > 0 {
		usageData, _ := json.Marshal(types.Usage{OutputTokens: uint64(event.Usage.OutputTokens)})
		result.Delta = usageData
	}
	if event.Delta.StopReason != "" {
		result.Type = "response.completed"
		result.Done = true
	}
	return result, nil
}

func createStreamResponse(msg anthropic.Message, completed bool) *types.Response {
	status := types.ResponseStatusInProgress
	if completed {
		status = types.ResponseStatusCompleted
	}
	return &types.Response{
		ID:        string(msg.ID),
		Object:    "response",
		CreatedAt: float64(time.Now().Unix()),
		Model:     msg.Model,
		Status:    status,
		Output:    []types.OutputItem{},
	}
}

func generateStreamID(prefix string) string {
	return prefix + uuid.Must(uuid.NewRandom()).String()
}
