package openai

import (
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/responses"
	"github.com/pandelisz/jalla/internal/types"
)

// ToOpenAIRequest converts a jalla CreateResponseRequest to OpenAI ResponseNewParams.
func ToOpenAIRequest(req *types.CreateResponseRequest) responses.ResponseNewParams {
	params := responses.ResponseNewParams{
		Model: req.Model,
	}

	// Convert input
	if len(req.Input.Items) > 0 || len(req.Input.RawItems) > 0 {
		params.Input = toOpenAIInput(req.Input)
	} else if req.Input.Text != nil {
		params.Input = responses.ResponseNewParamsInputUnion{
			OfString: param.NewOpt(*req.Input.Text),
		}
	}

	// Optional fields
	if req.Instructions != nil {
		params.Instructions = param.NewOpt(*req.Instructions)
	}
	if req.MaxOutputTokens != nil {
		params.MaxOutputTokens = param.NewOpt(int64(*req.MaxOutputTokens))
	}
	if req.Temperature != nil {
		params.Temperature = param.NewOpt(*req.Temperature)
	}
	if req.TopP != nil {
		params.TopP = param.NewOpt(*req.TopP)
	}
	if req.User != nil {
		params.User = param.NewOpt(*req.User)
	}
	if req.PreviousResponseID != nil {
		params.PreviousResponseID = param.NewOpt(*req.PreviousResponseID)
	}
	if req.Store != nil {
		params.Store = param.NewOpt(*req.Store)
	}

	// Convert tools
	if len(req.Tools) > 0 {
		params.Tools = toOpenAITools(req.Tools)
	}

	// Tool choice
	if len(req.ToolChoice) > 0 {
		params.ToolChoice = toOpenAIToolChoice(req.ToolChoice)
	}

	// Parallel tool calls
	if req.ParallelToolCalls != nil {
		params.ParallelToolCalls = param.NewOpt(*req.ParallelToolCalls)
	}

	// Metadata
	if len(req.Metadata) > 0 {
		var metadata map[string]string
		if err := json.Unmarshal(req.Metadata, &metadata); err == nil {
			params.Metadata = metadata
		}
	}

	return params
}

// toOpenAIInput converts jalla Input to OpenAI input format.
func toOpenAIInput(input types.Input) responses.ResponseNewParamsInputUnion {
	items := input.AsItemsLossy()
	if len(items) == 0 {
		return responses.ResponseNewParamsInputUnion{}
	}

	var result responses.ResponseInputParam
	for _, item := range items {
		converted := toOpenAIInputItem(item)
		result = append(result, converted)
	}

	return responses.ResponseNewParamsInputUnion{
		OfInputItemList: result,
	}
}

// toOpenAIInputItem converts a single jalla InputItem to OpenAI format.
func toOpenAIInputItem(item types.InputItem) responses.ResponseInputItemUnionParam {
	switch item.Type {
	case "message":
		if item.Message == nil {
			return responses.ResponseInputItemUnionParam{}
		}
		return toOpenAIMessageItem(*item.Message)
	case "function_call":
		if item.FunctionCall == nil {
			return responses.ResponseInputItemUnionParam{}
		}
		return responses.ResponseInputItemParamOfFunctionCall(
			item.FunctionCall.Arguments,
			item.FunctionCall.CallID,
			item.FunctionCall.Name,
		)
	case "function_call_output":
		if item.FunctionCallOutput == nil {
			return responses.ResponseInputItemUnionParam{}
		}
		return responses.ResponseInputItemParamOfFunctionCallOutput(
			item.FunctionCallOutput.CallID,
			item.FunctionCallOutput.Output,
		)
	case "reasoning":
		if item.Reasoning == nil {
			return responses.ResponseInputItemUnionParam{}
		}
		return responses.ResponseInputItemParamOfReasoning(
			item.Reasoning.ID,
			nil,
		)
	}
	return responses.ResponseInputItemUnionParam{}
}

// toOpenAIMessageItem converts a jalla InputMessage to OpenAI format.
func toOpenAIMessageItem(msg types.InputMessage) responses.ResponseInputItemUnionParam {
	role := responses.EasyInputMessageRoleUser
	switch msg.Role {
	case types.RoleAssistant:
		role = responses.EasyInputMessageRoleAssistant
	case types.RoleSystem:
		role = responses.EasyInputMessageRoleSystem
	case types.RoleDeveloper:
		role = responses.EasyInputMessageRoleDeveloper
	}

	// Handle simple text content
	if msg.Content.Text != nil {
		return responses.ResponseInputItemParamOfMessage(*msg.Content.Text, role)
	}

	// Handle content parts
	if len(msg.Content.Parts) > 0 {
		var content responses.ResponseInputMessageContentListParam
		for _, part := range msg.Content.Parts {
			switch part.Type {
			case "input_text":
				if part.InputText != nil {
					content = append(content, responses.ResponseInputContentUnionParam{
						OfInputText: &responses.ResponseInputTextParam{
							Type: "input_text",
							Text: part.InputText.Text,
						},
					})
				}
			case "input_image":
				if part.InputImage != nil && part.InputImage.ImageURL != nil {
					detail := responses.ResponseInputImageDetailAuto
					if part.InputImage.Detail != nil {
						detail = responses.ResponseInputImageDetail(*part.InputImage.Detail)
					}
					content = append(content, responses.ResponseInputContentUnionParam{
						OfInputImage: &responses.ResponseInputImageParam{
							Type:     "input_image",
							ImageURL: param.NewOpt(*part.InputImage.ImageURL),
							Detail:   detail,
						},
					})
				}
			}
		}
		return responses.ResponseInputItemParamOfMessage(content, role)
	}

	return responses.ResponseInputItemParamOfMessage("", role)
}

// toOpenAITools converts jalla Tools to OpenAI tools format.
func toOpenAITools(tools []types.Tool) []responses.ToolUnionParam {
	var result []responses.ToolUnionParam
	for _, tool := range tools {
		switch tool.Type {
		case "function":
			if tool.Function != nil {
				fn := responses.FunctionToolParam{
					Name: tool.Function.Name,
				}
				if tool.Function.Description != nil {
					fn.Description = param.NewOpt(*tool.Function.Description)
				}
				if tool.Function.Parameters != nil {
					// Convert json.RawMessage to map[string]any
					var params map[string]any
					if err := json.Unmarshal(tool.Function.Parameters, &params); err == nil {
						fn.Parameters = params
					}
				}
				if tool.Function.Strict != nil {
					fn.Strict = param.NewOpt(*tool.Function.Strict)
				}
				result = append(result, responses.ToolUnionParam{OfFunction: &fn})
			}
		case "web_search_preview":
			result = append(result, responses.ToolUnionParam{
				OfWebSearchPreview: &responses.WebSearchPreviewToolParam{},
			})
		}
	}
	return result
}

// toOpenAIToolChoice converts a tool choice JSON to OpenAI format.
func toOpenAIToolChoice(data json.RawMessage) responses.ResponseNewParamsToolChoiceUnion {
	// Try string first
	var strChoice string
	if err := json.Unmarshal(data, &strChoice); err == nil {
		return responses.ResponseNewParamsToolChoiceUnion{
			OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptions(strChoice)),
		}
	}

	// Try object for function tool choice
	var objChoice struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &objChoice); err == nil && objChoice.Type == "function" {
		return responses.ResponseNewParamsToolChoiceUnion{
			OfFunctionTool: &responses.ToolChoiceFunctionParam{
				Name: objChoice.Name,
				Type: "function",
			},
		}
	}

	return responses.ResponseNewParamsToolChoiceUnion{}
}

// FromOpenAIResponse converts an OpenAI Response to jalla types.Response.
func FromOpenAIResponse(resp *responses.Response) *types.Response {
	if resp == nil {
		return nil
	}

	result := &types.Response{
		ID:        resp.ID,
		Object:    "response",
		CreatedAt: resp.CreatedAt,
		Model:     string(resp.Model),
		Status:    fromOpenAIStatus(resp.Status),
		Output:    fromOpenAIOutput(resp.Output),
	}

	if resp.Usage.TotalTokens > 0 {
		result.Usage = &types.Usage{
			InputTokens:  uint64(resp.Usage.InputTokens),
			OutputTokens: uint64(resp.Usage.OutputTokens),
			TotalTokens:  uint64(resp.Usage.TotalTokens),
		}
	}

	if resp.Error.Code != "" {
		result.Error = &types.ResponseError{
			Code:    string(resp.Error.Code),
			Message: resp.Error.Message,
		}
		result.Status = types.ResponseStatusFailed
	}

	return result
}

// fromOpenAIStatus converts OpenAI response status to jalla status.
func fromOpenAIStatus(status responses.ResponseStatus) types.ResponseStatus {
	switch status {
	case responses.ResponseStatusCompleted:
		return types.ResponseStatusCompleted
	case responses.ResponseStatusFailed:
		return types.ResponseStatusFailed
	case responses.ResponseStatusInProgress:
		return types.ResponseStatusInProgress
	case responses.ResponseStatusIncomplete:
		return types.ResponseStatusIncomplete
	default:
		return types.ResponseStatusFailed
	}
}

// fromOpenAIOutput converts OpenAI output items to jalla OutputItem slice.
func fromOpenAIOutput(items []responses.ResponseOutputItemUnion) []types.OutputItem {
	var result []types.OutputItem
	for _, item := range items {
		if converted := fromOpenAIOutputItem(item); converted != nil {
			result = append(result, *converted)
		}
	}
	return result
}

// fromOpenAIOutputItem converts a single OpenAI output item to jalla format.
func fromOpenAIOutputItem(item responses.ResponseOutputItemUnion) *types.OutputItem {
	switch item.Type {
	case "message":
		return fromOpenAIMessage(item)
	case "function_call":
		return fromOpenAIFunctionCall(item)
	case "reasoning":
		return fromOpenAIReasoning(item)
	}
	return nil
}

// fromOpenAIMessage converts an OpenAI message output to jalla format.
func fromOpenAIMessage(item responses.ResponseOutputItemUnion) *types.OutputItem {
	msg := &types.OutputMessage{
		ID:     item.ID,
		Role:   string(item.Role),
		Status: item.Status,
	}

	for _, content := range item.Content {
		switch content.Type {
		case "output_text":
			msg.Content = append(msg.Content, types.OutputContent{
				Type: "output_text",
				OutputText: &types.OutputText{
					Text: content.Text,
				},
			})
		case "refusal":
			msg.Content = append(msg.Content, types.OutputContent{
				Type: "refusal",
				Refusal: &types.Refusal{
					Refusal: content.Refusal,
				},
			})
		}
	}

	return &types.OutputItem{
		Type:    "message",
		Message: msg,
	}
}

// fromOpenAIFunctionCall converts an OpenAI function call to jalla format.
func fromOpenAIFunctionCall(item responses.ResponseOutputItemUnion) *types.OutputItem {
	fc := &types.OutputFunctionCall{
		ID:        item.ID,
		CallID:    item.CallID,
		Name:      item.Name,
		Arguments: item.Arguments.OfString,
		Status:    item.Status,
	}
	return &types.OutputItem{
		Type:         "function_call",
		FunctionCall: fc,
	}
}

// fromOpenAIReasoning converts an OpenAI reasoning item to jalla format.
func fromOpenAIReasoning(item responses.ResponseOutputItemUnion) *types.OutputItem {
	reasoning := &types.OutputReasoning{
		ID: item.ID,
	}
	// Note: Reasoning summary content would be parsed from item.Content
	// For now, we return the basic reasoning item
	return &types.OutputItem{
		Type:      "reasoning",
		Reasoning: reasoning,
	}
}

// FromOpenAIStreamEvent converts an OpenAI streaming event to jalla types.ResponseStreamEvent.
func FromOpenAIStreamEvent(event responses.ResponseStreamEventUnion) (*types.ResponseStreamEvent, error) {
	result := &types.ResponseStreamEvent{
		Type: event.Type,
	}

	switch event.Type {
	case "response.output_item.added", "response.output_item.done":
		if event.Item.ID != "" {
			data, err := json.Marshal(event.Item)
			if err != nil {
				return nil, fmt.Errorf("marshal output item: %w", err)
			}
			result.Delta = data
		}
	case "response.content_part.added", "response.content_part.done":
		// Check if this is a content part with text or refusal
		if event.Part.Type == "output_text" || event.Part.Type == "refusal" {
			data, err := json.Marshal(event.Part)
			if err != nil {
				return nil, fmt.Errorf("marshal content part: %w", err)
			}
			result.Delta = data
		}
	case "response.output_text.delta":
		if event.Delta != "" {
			result.Delta = json.RawMessage(fmt.Sprintf(`{"text":%q}`, event.Delta))
		}
	case "response.completed":
		result.Response = FromOpenAIResponse(&event.Response)
		result.Done = true
	case "response.failed":
		result.Done = true
		result.Response = FromOpenAIResponse(&event.Response)
	}

	return result, nil
}