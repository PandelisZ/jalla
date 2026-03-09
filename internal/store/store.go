// Package store provides storage backends for response timelines.
// It supports both in-memory and Redis/Valkey backends for storing
// conversation context that can be retrieved via previous_response_id.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/pandelisz/jalla/internal/types"
)

var (
	// ErrNotFound is returned when a response timeline is not found in the store.
	ErrNotFound = errors.New("response timeline not found")

	// ErrInvalidID is returned when an invalid response ID is provided.
	ErrInvalidID = errors.New("invalid response ID")

	// ErrStorageFailed is returned when a storage operation fails.
	ErrStorageFailed = errors.New("storage operation failed")

	// ErrSerializationFailed is returned when JSON serialization/deserialization fails.
	ErrSerializationFailed = errors.New("serialization failed")
)

// Store defines the interface for response storage backends.
// Implementations must be thread-safe and support context cancellation.
type Store interface {
	// Get retrieves a response timeline by ID.
	// Returns ErrNotFound if the timeline does not exist.
	Get(ctx context.Context, id string) ([]types.InputItem, error)

	// Put stores a response timeline by ID.
	// Overwrites any existing entry with the same ID.
	Put(ctx context.Context, id string, items []types.InputItem) error

	// Delete removes a stored response timeline.
	// Returns nil if the timeline does not exist (idempotent).
	Delete(ctx context.Context, id string) error

	// Exists checks if a response timeline exists in the store.
	Exists(ctx context.Context, id string) (bool, error)
}

// Timeline is a type alias for a slice of InputItems representing a conversation.
type Timeline = []types.InputItem

// MergeTimelines merges multiple timelines into a single timeline.
// This is useful when combining the original request input with the response output
// to create a complete conversation history.
func MergeTimelines(timelines ...Timeline) Timeline {
	var result Timeline
	for _, t := range timelines {
		result = append(result, t...)
	}
	return result
}

// ResponseToTimeline converts a Response's output items into a timeline of InputItems.
// This is used to store a response so it can be used as context for future requests.
func ResponseToTimeline(resp *types.Response) Timeline {
	if resp == nil || len(resp.Output) == 0 {
		return nil
	}

	var timeline Timeline
	for _, output := range resp.Output {
		if item := OutputItemToInputItem(output); item != nil {
			timeline = append(timeline, *item)
		}
	}
	return timeline
}

// OutputItemToInputItem converts an OutputItem to an InputItem for storage.
// Returns nil if the output item type is not supported.
func OutputItemToInputItem(output types.OutputItem) *types.InputItem {
	switch output.Type {
	case "message":
		if output.Message == nil {
			return nil
		}
		return &types.InputItem{
			Type: "message",
			Message: &types.InputMessage{
				Role:    types.RoleAssistant,
				Content: outputContentToMessageContent(output.Message.Content),
			},
		}

	case "function_call":
		if output.FunctionCall == nil {
			return nil
		}
		return &types.InputItem{
			Type: "function_call",
			FunctionCall: &types.InputFunctionCall{
				CallID:           output.FunctionCall.CallID,
				Name:             output.FunctionCall.Name,
				Arguments:        output.FunctionCall.Arguments,
				ThoughtSignature: output.FunctionCall.ThoughtSignature,
			},
		}

	case "reasoning":
		if output.Reasoning == nil {
			return nil
		}
		return &types.InputItem{
			Type: "reasoning",
			Reasoning: &types.InputReasoning{
				ID:      output.Reasoning.ID,
				Summary: output.Reasoning.Summary,
			},
		}

	default:
		return nil
	}
}

// outputContentToMessageContent converts output content to input message content.
func outputContentToMessageContent(contents []types.OutputContent) types.MessageContent {
	if len(contents) == 0 {
		return types.MessageContent{}
	}

	// If there's only one text content, return it as a simple string
	if len(contents) == 1 && contents[0].Type == "output_text" && contents[0].OutputText != nil {
		text := contents[0].OutputText.Text
		return types.MessageContent{Text: &text}
	}

	// Otherwise, convert to parts
	var parts []types.ContentPart
	for _, content := range contents {
		switch content.Type {
		case "output_text":
			if content.OutputText != nil {
				parts = append(parts, types.ContentPart{
					Type:      "input_text",
					InputText: &types.InputText{Text: content.OutputText.Text},
				})
			}
		case "refusal":
			if content.Refusal != nil {
				parts = append(parts, types.ContentPart{
					Type: "input_text",
					InputText: &types.InputText{
						Text: fmt.Sprintf("[Refusal: %s]", content.Refusal.Refusal),
					},
				})
			}
		}
	}

	return types.MessageContent{Parts: parts}
}

// InputItemsFromRequest extracts input items from a CreateResponseRequest.
// Handles string input, item arrays, and raw JSON input.
func InputItemsFromRequest(req *types.CreateResponseRequest) Timeline {
	if req == nil || req.Input.Text == nil && len(req.Input.Items) == 0 && len(req.Input.RawItems) == 0 {
		return nil
	}

	// If we already have parsed items, use them
	if len(req.Input.Items) > 0 {
		return req.Input.Items
	}

	// If we have raw items, try to parse them
	if len(req.Input.RawItems) > 0 {
		return req.Input.AsItemsLossy()
	}

	// If we have text input, create a single message item
	if req.Input.Text != nil {
		return Timeline{
			{
				Type: "message",
				Message: &types.InputMessage{
					Role:    types.RoleUser,
					Content: types.MessageContent{Text: req.Input.Text},
				},
			},
		}
	}

	return nil
}

// BuildContextTimeline builds a complete timeline from a request and optional stored context.
// This is used when processing a request with previous_response_id to hydrate the context.
func BuildContextTimeline(req *types.CreateResponseRequest, storedTimeline Timeline) Timeline {
	// Start with the stored timeline (previous conversation context)
	var result Timeline
	if len(storedTimeline) > 0 {
		result = append(result, storedTimeline...)
	}

	// Append the new input items from the request
	if req != nil {
		newItems := InputItemsFromRequest(req)
		if len(newItems) > 0 {
			result = append(result, newItems...)
		}
	}

	return result
}

// TimelineSize returns the number of items in a timeline.
func TimelineSize(t Timeline) int {
	return len(t)
}

// TimelineIsEmpty checks if a timeline has no items.
func TimelineIsEmpty(t Timeline) bool {
	return len(t) == 0
}

// CloneTimeline creates a deep copy of a timeline.
// This is important for thread safety when passing timelines between goroutines.
func CloneTimeline(t Timeline) Timeline {
	if len(t) == 0 {
		return nil
	}

	result := make(Timeline, len(t))
	for i, item := range t {
		result[i] = cloneInputItem(item)
	}
	return result
}

// cloneInputItem creates a deep copy of an InputItem.
func cloneInputItem(item types.InputItem) types.InputItem {
	clone := types.InputItem{
		Type: item.Type,
	}

	switch item.Type {
	case "message":
		if item.Message != nil {
			clone.Message = &types.InputMessage{
				Role:  item.Message.Role,
				Phase: item.Message.Phase,
			}
			if item.Message.Content.Text != nil {
				text := *item.Message.Content.Text
				clone.Message.Content.Text = &text
			}
			if len(item.Message.Content.Parts) > 0 {
				clone.Message.Content.Parts = make([]types.ContentPart, len(item.Message.Content.Parts))
				copy(clone.Message.Content.Parts, item.Message.Content.Parts)
			}
			if len(item.Message.Content.Raw) > 0 {
				clone.Message.Content.Raw = make([]byte, len(item.Message.Content.Raw))
				copy(clone.Message.Content.Raw, item.Message.Content.Raw)
			}
		}

	case "function_call":
		if item.FunctionCall != nil {
			clone.FunctionCall = &types.InputFunctionCall{
				CallID:    item.FunctionCall.CallID,
				Name:      item.FunctionCall.Name,
				Arguments: item.FunctionCall.Arguments,
			}
			if item.FunctionCall.ThoughtSignature != nil {
				sig := *item.FunctionCall.ThoughtSignature
				clone.FunctionCall.ThoughtSignature = &sig
			}
		}

	case "function_call_output":
		if item.FunctionCallOutput != nil {
			clone.FunctionCallOutput = &types.InputFunctionCallOutput{
				CallID: item.FunctionCallOutput.CallID,
				Output: item.FunctionCallOutput.Output,
			}
		}

	case "reasoning":
		if item.Reasoning != nil {
			clone.Reasoning = &types.InputReasoning{
				ID: item.Reasoning.ID,
			}
			if item.Reasoning.EncryptedContent != nil {
				enc := *item.Reasoning.EncryptedContent
				clone.Reasoning.EncryptedContent = &enc
			}
			if len(item.Reasoning.Summary) > 0 {
				clone.Reasoning.Summary = make([]types.SummaryText, len(item.Reasoning.Summary))
				copy(clone.Reasoning.Summary, item.Reasoning.Summary)
			}
		}
	}

	return clone
}

// LastMessageRole returns the role of the last message in the timeline, or empty string if none.
func LastMessageRole(t Timeline) types.Role {
	for i := len(t) - 1; i >= 0; i-- {
		if t[i].Type == "message" && t[i].Message != nil {
			return t[i].Message.Role
		}
	}
	return ""
}

// FilterMessagesByRole returns all messages in the timeline with the specified role.
func FilterMessagesByRole(t Timeline, role types.Role) Timeline {
	var result Timeline
	for _, item := range t {
		if item.Type == "message" && item.Message != nil && item.Message.Role == role {
			result = append(result, item)
		}
	}
	return result
}

// ContainsFunctionCalls checks if the timeline contains any function call items.
func ContainsFunctionCalls(t Timeline) bool {
	for _, item := range t {
		if item.Type == "function_call" {
			return true
		}
	}
	return false
}

// GetFunctionCallOutputs returns all function call output items from the timeline.
func GetFunctionCallOutputs(t Timeline) Timeline {
	var result Timeline
	for _, item := range t {
		if item.Type == "function_call_output" {
			result = append(result, item)
		}
	}
	return result
}

// GetPendingFunctionCalls returns function call items that don't have corresponding outputs.
func GetPendingFunctionCalls(t Timeline) Timeline {
	outputs := make(map[string]bool)
	for _, item := range t {
		if item.Type == "function_call_output" && item.FunctionCallOutput != nil {
			outputs[item.FunctionCallOutput.CallID] = true
		}
	}

	var pending Timeline
	for _, item := range t {
		if item.Type == "function_call" && item.FunctionCall != nil {
			if !outputs[item.FunctionCall.CallID] {
				pending = append(pending, item)
			}
		}
	}
	return pending
}

// ValidateID checks if a response ID is valid (non-empty and well-formed).
func ValidateID(id string) error {
	if id == "" {
		return fmt.Errorf("%w: ID is empty", ErrInvalidID)
	}
	// Response IDs should start with "resp_" prefix
	if len(id) < 5 || id[:5] != "resp_" {
		return fmt.Errorf("%w: ID must start with 'resp_' prefix", ErrInvalidID)
	}
	return nil
}

// TimelineToRequestInput converts a timeline to the input format expected by CreateResponseRequest.
// This is useful when preparing a request with hydrated context.
func TimelineToRequestInput(t Timeline) []types.InputItem {
	return CloneTimeline(t)
}

// StripFunctionCallOutputs removes function call output items from a timeline.
// This is useful when creating a new request context that shouldn't include
// the outputs from previous turns (they'll be provided separately).
func StripFunctionCallOutputs(t Timeline) Timeline {
	var result Timeline
	for _, item := range t {
		if item.Type != "function_call_output" {
			result = append(result, item)
		}
	}
	return result
}

// TruncateTimeline limits the timeline to a maximum number of items.
// If the timeline is already within the limit, it returns the original.
// Otherwise, returns the last maxItems items (most recent).
func TruncateTimeline(t Timeline, maxItems int) Timeline {
	if len(t) <= maxItems {
		return CloneTimeline(t)
	}
	start := len(t) - maxItems
	return CloneTimeline(t[start:])
}

// TruncateTimelineFromStart limits the timeline to a maximum number of items,
// keeping the earliest items instead of the most recent.
func TruncateTimelineFromStart(t Timeline, maxItems int) Timeline {
	if len(t) <= maxItems {
		return CloneTimeline(t)
	}
	return CloneTimeline(t[:maxItems])
}

// ValidateTimeline checks that all items in a timeline are valid.
func ValidateTimeline(t Timeline) error {
	for i, item := range t {
		if err := validateInputItem(item); err != nil {
			return fmt.Errorf("item %d: %w", i, err)
		}
	}
	return nil
}

// validateInputItem checks that a single input item is valid.
func validateInputItem(item types.InputItem) error {
	switch item.Type {
	case "message":
		if item.Message == nil {
			return errors.New("message item has nil Message field")
		}
		if item.Message.Role == "" {
			return errors.New("message item has empty role")
		}

	case "function_call":
		if item.FunctionCall == nil {
			return errors.New("function_call item has nil FunctionCall field")
		}
		if item.FunctionCall.CallID == "" {
			return errors.New("function_call item has empty call_id")
		}
		if item.FunctionCall.Name == "" {
			return errors.New("function_call item has empty name")
		}

	case "function_call_output":
		if item.FunctionCallOutput == nil {
			return errors.New("function_call_output item has nil FunctionCallOutput field")
		}
		if item.FunctionCallOutput.CallID == "" {
			return errors.New("function_call_output item has empty call_id")
		}

	case "reasoning":
		if item.Reasoning == nil {
			return errors.New("reasoning item has nil Reasoning field")
		}

	default:
		return fmt.Errorf("unknown item type: %s", item.Type)
	}

	return nil
}

// EstimateTimelineSize estimates the approximate size of a timeline in bytes.
// This is a rough estimate useful for cache size management.
func EstimateTimelineSize(t Timeline) int {
	size := 0
	for _, item := range t {
		size += estimateInputItemSize(item)
	}
	return size
}

// estimateInputItemSize estimates the size of a single input item.
func estimateInputItemSize(item types.InputItem) int {
	size := len(item.Type)

	switch item.Type {
	case "message":
		if item.Message != nil {
			size += len(item.Message.Role)
			if item.Message.Content.Text != nil {
				size += len(*item.Message.Content.Text)
			}
			for _, part := range item.Message.Content.Parts {
				if part.InputText != nil {
					size += len(part.InputText.Text)
				}
			}
		}

	case "function_call":
		if item.FunctionCall != nil {
			size += len(item.FunctionCall.CallID)
			size += len(item.FunctionCall.Name)
			size += len(item.FunctionCall.Arguments)
		}

	case "function_call_output":
		if item.FunctionCallOutput != nil {
			size += len(item.FunctionCallOutput.CallID)
			size += len(item.FunctionCallOutput.Output)
		}

	case "reasoning":
		if item.Reasoning != nil {
			size += len(item.Reasoning.ID)
			for _, summary := range item.Reasoning.Summary {
				size += len(summary.Text)
			}
		}
	}

	return size
}

// TimelineStats provides statistics about a timeline.
type TimelineStats struct {
	TotalItems           int
	MessageItems         int
	FunctionCallItems    int
	FunctionOutputItems  int
	ReasoningItems       int
	TotalMessagesSize    int
	TotalArgumentsSize   int
	TotalOutputsSize     int
	EstimatedSizeBytes   int
}

// GetTimelineStats returns statistics about a timeline.
func GetTimelineStats(t Timeline) TimelineStats {
	stats := TimelineStats{
		TotalItems:         len(t),
		EstimatedSizeBytes: EstimateTimelineSize(t),
	}

	for _, item := range t {
		switch item.Type {
		case "message":
			stats.MessageItems++
			if item.Message != nil {
				if item.Message.Content.Text != nil {
					stats.TotalMessagesSize += len(*item.Message.Content.Text)
				}
				for _, part := range item.Message.Content.Parts {
					if part.InputText != nil {
						stats.TotalMessagesSize += len(part.InputText.Text)
					}
				}
			}

		case "function_call":
			stats.FunctionCallItems++
			if item.FunctionCall != nil {
				stats.TotalArgumentsSize += len(item.FunctionCall.Arguments)
			}

		case "function_call_output":
			stats.FunctionOutputItems++
			if item.FunctionCallOutput != nil {
				stats.TotalOutputsSize += len(item.FunctionCallOutput.Output)
			}

		case "reasoning":
			stats.ReasoningItems++
		}
	}

	return stats
}

// String returns a human-readable summary of timeline statistics.
func (s TimelineStats) String() string {
	return fmt.Sprintf(
		"TimelineStats{Total: %d (messages=%d, function_calls=%d, outputs=%d, reasoning=%d), Size: ~%d bytes}",
		s.TotalItems, s.MessageItems, s.FunctionCallItems, s.FunctionOutputItems, s.ReasoningItems, s.EstimatedSizeBytes,
	)
}

// CountItemsByType returns the count of items of each type in the timeline.
func CountItemsByType(t Timeline) map[string]int {
	counts := make(map[string]int)
	for _, item := range t {
		counts[item.Type]++
	}
	return counts
}

// FilterTimeline returns a new timeline containing only items that match the predicate.
func FilterTimeline(t Timeline, predicate func(types.InputItem) bool) Timeline {
	var result Timeline
	for _, item := range t {
		if predicate(item) {
			result = append(result, item)
		}
	}
	return result
}

// FindLastItem returns the last item in the timeline that matches the predicate.
// Returns nil if no matching item is found.
func FindLastItem(t Timeline, predicate func(types.InputItem) bool) *types.InputItem {
	for i := len(t) - 1; i >= 0; i-- {
		if predicate(t[i]) {
			return &t[i]
		}
	}
	return nil
}

// FindFirstItem returns the first item in the timeline that matches the predicate.
// Returns nil if no matching item is found.
func FindFirstItem(t Timeline, predicate func(types.InputItem) bool) *types.InputItem {
	for i := range t {
		if predicate(t[i]) {
			return &t[i]
		}
	}
	return nil
}

// ExtractMessageTexts extracts all text content from message items in the timeline.
func ExtractMessageTexts(t Timeline) []string {
	var texts []string
	for _, item := range t {
		if item.Type == "message" && item.Message != nil {
			if item.Message.Content.Text != nil {
				texts = append(texts, *item.Message.Content.Text)
			} else {
				for _, part := range item.Message.Content.Parts {
					if part.InputText != nil {
						texts = append(texts, part.InputText.Text)
					}
				}
			}
		}
	}
	return texts
}

// GetLastUserMessage returns the last user message in the timeline.
// Returns nil if no user message is found.
func GetLastUserMessage(t Timeline) *types.InputItem {
	return FindLastItem(t, func(item types.InputItem) bool {
		return item.Type == "message" && item.Message != nil && item.Message.Role == types.RoleUser
	})
}

// GetLastAssistantMessage returns the last assistant message in the timeline.
// Returns nil if no assistant message is found.
func GetLastAssistantMessage(t Timeline) *types.InputItem {
	return FindLastItem(t, func(item types.InputItem) bool {
		return item.Type == "message" && item.Message != nil && item.Message.Role == types.RoleAssistant
	})
}

// AppendItems appends items to a timeline, returning a new timeline.
// Does not modify the original timeline.
func AppendItems(t Timeline, items ...types.InputItem) Timeline {
	result := CloneTimeline(t)
	result = append(result, items...)
	return result
}

// PrependItems prepends items to a timeline, returning a new timeline.
// Does not modify the original timeline.
func PrependItems(t Timeline, items ...types.InputItem) Timeline {
	result := make(Timeline, len(items)+len(t))
	copy(result, items)
	copy(result[len(items):], CloneTimeline(t))
	return result
}

// JoinAdjacentMessages combines consecutive messages from the same role into single messages.
// This is useful for reducing token count when sending to LLM APIs.
func JoinAdjacentMessages(t Timeline) Timeline {
	if len(t) == 0 {
		return nil
	}

	var result Timeline
	var currentGroup *types.InputItem

	for i := range t {
		item := &t[i]
		if item.Type != "message" || item.Message == nil {
			// Non-message item - flush current group if any
			if currentGroup != nil {
				result = append(result, *currentGroup)
				currentGroup = nil
			}
			result = append(result, *item)
			continue
		}

		if currentGroup == nil {
			// Start new group
			cloned := cloneInputItem(*item)
			currentGroup = &cloned
			continue
		}

		// Check if same role
		if currentGroup.Message.Role == item.Message.Role {
			// Join content
			joinedContent := joinMessageContents(currentGroup.Message.Content, item.Message.Content)
			currentGroup.Message.Content = joinedContent
		} else {
			// Different role - flush current and start new
			result = append(result, *currentGroup)
			cloned := cloneInputItem(*item)
			currentGroup = &cloned
		}
	}

	// Flush final group
	if currentGroup != nil {
		result = append(result, *currentGroup)
	}

	return result
}

// joinMessageContents combines two message contents into one.
func joinMessageContents(a, b types.MessageContent) types.MessageContent {
	// If both have text, concatenate with newline
	if a.Text != nil && b.Text != nil {
		joined := *a.Text + "\n" + *b.Text
		return types.MessageContent{Text: &joined}
	}

	// Convert both to parts and combine
	var parts []types.ContentPart

	// Add parts from a
	if a.Text != nil {
		parts = append(parts, types.ContentPart{
			Type:      "input_text",
			InputText: &types.InputText{Text: *a.Text},
		})
	} else {
		parts = append(parts, a.Parts...)
	}

	// Add separator
	parts = append(parts, types.ContentPart{
		Type:      "input_text",
		InputText: &types.InputText{Text: "\n"},
	})

	// Add parts from b
	if b.Text != nil {
		parts = append(parts, types.ContentPart{
			Type:      "input_text",
			InputText: &types.InputText{Text: *b.Text},
		})
	} else {
		parts = append(parts, b.Parts...)
	}

	return types.MessageContent{Parts: parts}
}

// PartitionTimeline splits a timeline into chunks of specified maximum size.
// This is useful when batching large contexts.
func PartitionTimeline(t Timeline, chunkSize int) []Timeline {
	if len(t) == 0 {
		return nil
	}
	if chunkSize <= 0 {
		return []Timeline{CloneTimeline(t)}
	}

	var chunks []Timeline
	for i := 0; i < len(t); i += chunkSize {
		end := i + chunkSize
		if end > len(t) {
			end = len(t)
		}
		chunks = append(chunks, CloneTimeline(t[i:end]))
	}
	return chunks
}

// CompactTimeline removes unnecessary items while preserving conversation flow.
// This is useful for reducing context size when approaching token limits.
func CompactTimeline(t Timeline, keepReasoning bool) Timeline {
	var result Timeline
	for _, item := range t {
		switch item.Type {
		case "message", "function_call", "function_call_output":
			result = append(result, item)
		case "reasoning":
			if keepReasoning {
				result = append(result, item)
			}
		}
	}
	return result
}

// DedupTimeline removes duplicate consecutive items of the same type and content.
func DedupTimeline(t Timeline) Timeline {
	if len(t) == 0 {
		return nil
	}

	var result Timeline
	for i, item := range t {
		if i == 0 || !itemsEqual(t[i-1], item) {
			result = append(result, item)
		}
	}
	return result
}

// itemsEqual checks if two input items are equal in type and content.
func itemsEqual(a, b types.InputItem) bool {
	if a.Type != b.Type {
		return false
	}

	switch a.Type {
	case "message":
		if a.Message == nil || b.Message == nil {
			return a.Message == b.Message
		}
		return a.Message.Role == b.Message.Role &&
			a.Message.Content.AsText() == b.Message.Content.AsText()

	case "function_call":
		if a.FunctionCall == nil || b.FunctionCall == nil {
			return a.FunctionCall == b.FunctionCall
		}
		return a.FunctionCall.CallID == b.FunctionCall.CallID

	case "function_call_output":
		if a.FunctionCallOutput == nil || b.FunctionCallOutput == nil {
			return a.FunctionCallOutput == b.FunctionCallOutput
		}
		return a.FunctionCallOutput.CallID == b.FunctionCallOutput.CallID

	case "reasoning":
		if a.Reasoning == nil || b.Reasoning == nil {
			return a.Reasoning == b.Reasoning
		}
		return a.Reasoning.ID == b.Reasoning.ID

	default:
		return false
	}
}

// EmptyTimeline returns an empty timeline.
func EmptyTimeline() Timeline {
	return Timeline{}
}

// IsValidResponseID checks if a string is a valid response ID format.
func IsValidResponseID(id string) bool {
	return ValidateID(id) == nil
}

// ExtractResponseIDFromPreviousResponseID safely extracts the ID portion after the prefix.
// Returns the original ID if it doesn't have the expected prefix.
func ExtractResponseIDFromPreviousResponseID(id string) string {
	const prefix = "resp_"
	if len(id) > len(prefix) && id[:len(prefix)] == prefix {
		return id
	}
	return id
}

// SanitizeTimelineForStorage removes any sensitive or unnecessary data from a timeline
// before storing it. Currently, this is a pass-through but can be extended.
func SanitizeTimelineForStorage(t Timeline) Timeline {
	// For now, just return a clone. Future implementations might:
	// - Remove PII
	// - Truncate very long outputs
	// - Remove internal metadata
	return CloneTimeline(t)
}

// FormatTimelineForDebugging returns a human-readable string representation of a timeline.
// This is useful for logging and debugging.
func FormatTimelineForDebugging(t Timeline) string {
	if len(t) == 0 {
		return "[empty timeline]"
	}

	result := fmt.Sprintf("Timeline (%d items):\n", len(t))
	for i, item := range t {
		switch item.Type {
		case "message":
			if item.Message != nil {
				result += fmt.Sprintf("  [%d] message (role=%s): %s\n",
					i, item.Message.Role, truncateString(item.Message.Content.AsText(), 50))
			}
		case "function_call":
			if item.FunctionCall != nil {
				result += fmt.Sprintf("  [%d] function_call (call_id=%s, name=%s)\n",
					i, item.FunctionCall.CallID, item.FunctionCall.Name)
			}
		case "function_call_output":
			if item.FunctionCallOutput != nil {
				result += fmt.Sprintf("  [%d] function_call_output (call_id=%s)\n",
					i, item.FunctionCallOutput.CallID)
			}
		case "reasoning":
			if item.Reasoning != nil {
				result += fmt.Sprintf("  [%d] reasoning (id=%s)\n", i, item.Reasoning.ID)
			}
		default:
			result += fmt.Sprintf("  [%d] unknown type: %s\n", i, item.Type)
		}
	}
	return result
}

// truncateString truncates a string to a maximum length, adding ellipsis if truncated.
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

// AsFunctionCallInput converts function_call items to function_call_output items
// with empty outputs. This is used when preparing context for tool use.
func AsFunctionCallInput(t Timeline) Timeline {
	var result Timeline
	for _, item := range t {
		if item.Type == "function_call" && item.FunctionCall != nil {
			// Convert function_call to function_call_output with empty output
			result = append(result, types.InputItem{
				Type: "function_call_output",
				FunctionCallOutput: &types.InputFunctionCallOutput{
					CallID: item.FunctionCall.CallID,
					Output: "", // Empty output, to be filled by tool execution
				},
			})
		} else {
			result = append(result, item)
		}
	}
	return result
}

// TransformForNextTurn prepares a timeline for the next turn of conversation.
// This includes:
// - Converting response output to input format
// - Ensuring proper ordering of items
// - Adding separator if needed
func TransformForNextTurn(responseTimeline, newInput Timeline) Timeline {
	// Start with the previous conversation context
	result := CloneTimeline(responseTimeline)

	// Add the new input
	result = append(result, CloneTimeline(newInput)...)

	// Deduplicate any consecutive identical items
	result = DedupTimeline(result)

	return result
}

// EnsureAssistantResponse ensures the timeline ends with an assistant message or function call.
// If the last item is from the user, this indicates we're waiting for a response.
func EnsureAssistantResponse(t Timeline) bool {
	if len(t) == 0 {
		return false
	}

	last := t[len(t)-1]
	if last.Type == "message" && last.Message != nil {
		return last.Message.Role == types.RoleAssistant
	}
	// Function calls and reasoning indicate assistant activity
	return last.Type == "function_call" || last.Type == "reasoning"
}

// IsWaitingForFunctionOutputs checks if the timeline indicates we're waiting
// for function call outputs (i.e., has pending function calls).
func IsWaitingForFunctionOutputs(t Timeline) bool {
	pending := GetPendingFunctionCalls(t)
	return len(pending) > 0
}

// CreateSystemMessage creates a system message input item.
func CreateSystemMessage(text string) types.InputItem {
	return types.InputItem{
		Type: "message",
		Message: &types.InputMessage{
			Role:    types.RoleSystem,
			Content: types.MessageContent{Text: &text},
		},
	}
}

// CreateUserMessage creates a user message input item.
func CreateUserMessage(text string) types.InputItem {
	return types.InputItem{
		Type: "message",
		Message: &types.InputMessage{
			Role:    types.RoleUser,
			Content: types.MessageContent{Text: &text},
		},
	}
}

// CreateAssistantMessage creates an assistant message input item.
func CreateAssistantMessage(text string) types.InputItem {
	return types.InputItem{
		Type: "message",
		Message: &types.InputMessage{
			Role:    types.RoleAssistant,
			Content: types.MessageContent{Text: &text},
		},
	}
}

// CreateFunctionCall creates a function call input item.
func CreateFunctionCall(callID, name, arguments string) types.InputItem {
	return types.InputItem{
		Type: "function_call",
		FunctionCall: &types.InputFunctionCall{
			CallID:    callID,
			Name:      name,
			Arguments: arguments,
		},
	}
}

// CreateFunctionCallOutput creates a function call output input item.
func CreateFunctionCallOutput(callID, output string) types.InputItem {
	return types.InputItem{
		Type: "function_call_output",
		FunctionCallOutput: &types.InputFunctionCallOutput{
			CallID: callID,
			Output: output,
		},
	}
}

// CreateReasoning creates a reasoning input item.
func CreateReasoning(id string, summary []types.SummaryText) types.InputItem {
	return types.InputItem{
		Type: "reasoning",
		Reasoning: &types.InputReasoning{
			ID:      id,
			Summary: summary,
		},
	}
}

// ContainsRole checks if the timeline contains any message with the specified role.
func ContainsRole(t Timeline, role types.Role) bool {
	for _, item := range t {
		if item.Type == "message" && item.Message != nil && item.Message.Role == role {
			return true
		}
	}
	return false
}

// HasSystemMessage checks if the timeline contains a system message.
func HasSystemMessage(t Timeline) bool {
	return ContainsRole(t, types.RoleSystem)
}

// PrependSystemMessage adds a system message at the beginning of the timeline
// if one doesn't already exist. Returns a new timeline.
func PrependSystemMessage(t Timeline, text string) Timeline {
	if HasSystemMessage(t) {
		return CloneTimeline(t)
	}
	systemMsg := CreateSystemMessage(text)
	return PrependItems(t, systemMsg)
}

// GetSystemMessage returns the first system message from the timeline, or nil.
func GetSystemMessage(t Timeline) *types.InputItem {
	return FindFirstItem(t, func(item types.InputItem) bool {
		return item.Type == "message" && item.Message != nil && item.Message.Role == types.RoleSystem
	})
}

// UpdateSystemMessage updates the first system message in the timeline, or prepends one.
// Returns a new timeline.
func UpdateSystemMessage(t Timeline, text string) Timeline {
	// If no system message, prepend one
	if !HasSystemMessage(t) {
		return PrependSystemMessage(t, text)
	}

	// Clone and update the first system message
	result := make(Timeline, len(t))
	for i, item := range t {
		cloned := cloneInputItem(item)
		if item.Type == "message" && item.Message != nil && item.Message.Role == types.RoleSystem {
			cloned.Message.Content = types.MessageContent{Text: &text}
			result[i] = cloned
			// Copy remaining items unchanged
			for j := i + 1; j < len(t); j++ {
				result[j] = cloneInputItem(t[j])
			}
			return result
		}
		result[i] = cloned
	}
	return result
}

// NormalizeRole normalizes a role string to a valid Role type.
// Returns RoleUser for unrecognized roles.
func NormalizeRole(role string) types.Role {
	switch role {
	case "user":
		return types.RoleUser
	case "assistant":
		return types.RoleAssistant
	case "system":
		return types.RoleSystem
	case "developer":
		return types.RoleDeveloper
	default:
		return types.RoleUser
	}
}

// RoleString returns the string representation of a role.
func RoleString(role types.Role) string {
	return string(role)
}

// IsValidRole checks if a role string is valid.
func IsValidRole(role string) bool {
	switch types.Role(role) {
	case types.RoleUser, types.RoleAssistant, types.RoleSystem, types.RoleDeveloper:
		return true
	default:
		return false
	}
}

// CountTokens estimates the token count of a timeline (rough heuristic).
// This is a simple estimate based on text length, not an exact count.
func CountTokens(t Timeline) int {
	tokens := 0
	for _, item := range t {
		// Base token cost per item
		tokens += 4

		switch item.Type {
		case "message":
			if item.Message != nil {
				// Role token
				tokens += 2
				// Content tokens (rough estimate: 1 token per 4 characters)
				text := item.Message.Content.AsText()
				tokens += len(text) / 4
			}

		case "function_call":
			if item.FunctionCall != nil {
				// Name and arguments
				tokens += len(item.FunctionCall.Name) / 4
				tokens += len(item.FunctionCall.Arguments) / 4
				tokens += 4 // Overhead
			}

		case "function_call_output":
			if item.FunctionCallOutput != nil {
				// Output content
				tokens += len(item.FunctionCallOutput.Output) / 4
				tokens += 2 // Overhead
			}

		case "reasoning":
			if item.Reasoning != nil {
				// Summary text
				for _, summary := range item.Reasoning.Summary {
					tokens += len(summary.Text) / 4
				}
				tokens += 4 // Overhead
			}
		}
	}
	return tokens
}

// EstimateCost estimates a rough cost indicator based on token count.
// This is not a monetary cost, but a relative complexity score.
func EstimateCost(t Timeline) float64 {
	tokens := CountTokens(t)
	// Base cost plus per-token cost
	return 0.001 + float64(tokens)*0.0001
}

// timelineEntry is an internal wrapper for memory store entries with TTL support.
type timelineEntry struct {
	items     Timeline
	expiresAt int64 // Unix timestamp, 0 means no expiration
}

// isExpired checks if an entry has expired.
func (e *timelineEntry) isExpired(now int64) bool {
	if e.expiresAt == 0 {
		return false
	}
	return now >= e.expiresAt
}

// shouldExpire determines if an entry should have an expiration set.
func shouldExpire(ttlSeconds int64) bool {
	return ttlSeconds > 0
}

// calculateExpiry calculates the expiry timestamp.
func calculateExpiry(now int64, ttlSeconds int64) int64 {
	if ttlSeconds <= 0 {
		return 0
	}
	return now + ttlSeconds
}

// Ensure interface compliance at compile time.
var _ Store = (*MemoryStore)(nil)

// init performs package-level initialization.
func init() {
	// Validate that Timeline type alias works correctly
	var _ Timeline = []types.InputItem{}
}
