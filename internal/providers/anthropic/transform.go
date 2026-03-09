// Package anthropic implements the Anthropic provider for jalla.
package anthropic

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/pandelisz/jalla/internal/types"
)

func ToAnthropicRequest(req *types.CreateResponseRequest) anthropic.MessageNewParams {
	params := anthropic.MessageNewParams{Model: req.Model}
	if req.MaxOutputTokens != nil {
		params.MaxTokens = int64(*req.MaxOutputTokens)
	} else {
		params.MaxTokens = 4096
	}
	if req.Temperature != nil {
		params.Temperature = anthropic.Float(*req.Temperature)
	}
	if req.TopP != nil {
		params.TopP = anthropic.Float(*req.TopP)
	}
	messages, systemPrompt := buildAnthropicMessages(req)
	params.Messages = messages
	if systemPrompt != "" {
		params.System = []anthropic.TextBlockParam{{Text: systemPrompt}}
	}
	if len(req.Tools) > 0 {
		params.Tools = toAnthropicTools(req.Tools)
	}
	if len(req.ToolChoice) > 0 {
		params.ToolChoice = toAnthropicToolChoice(req.ToolChoice)
	}
	return params
}

func buildAnthropicMessages(req *types.CreateResponseRequest) ([]anthropic.MessageParam, string) {
	var messages []anthropic.MessageParam
	var systemPrompt string
	items := req.Input.AsItemsLossy()
	for _, item := range items {
		switch item.Type {
		case "message":
			if item.Message != nil {
				msg := toAnthropicMessageParam(*item.Message)
				if item.Message.Role == types.RoleSystem {
					systemPrompt = extractTextContent(item.Message.Content)
				} else {
					messages = append(messages, msg)
				}
			}
		case "function_call":
			if item.FunctionCall != nil {
				input := make(map[string]any)
				_ = json.Unmarshal([]byte(item.FunctionCall.Arguments), &input)
				msg := anthropic.NewAssistantMessage(anthropic.NewToolUseBlock(item.FunctionCall.CallID, input, item.FunctionCall.Name))
				messages = append(messages, msg)
			}
		case "function_call_output":
			if item.FunctionCallOutput != nil {
				content := []anthropic.ContentBlockParamUnion{anthropic.NewToolResultBlock(item.FunctionCallOutput.CallID, item.FunctionCallOutput.Output, false)}
				msg := anthropic.NewUserMessage(content...)
				messages = append(messages, msg)
			}
		case "reasoning":
			if item.Reasoning != nil {
				content := reasoningToAnthropicContent(item.Reasoning)
				if len(content) > 0 {
					msg := anthropic.MessageParam{Role: anthropic.MessageParamRoleAssistant, Content: content}
					messages = append(messages, msg)
				}
			}
		}
	}
	messages = normalizeMessageOrder(messages)
	return messages, systemPrompt
}

func toAnthropicMessageParam(msg types.InputMessage) anthropic.MessageParam {
	role := anthropic.MessageParamRoleUser
	switch msg.Role {
	case types.RoleAssistant:
		role = anthropic.MessageParamRoleAssistant
	}
	content := messageContentToAnthropicContent(msg.Content)
	return anthropic.MessageParam{Role: role, Content: content}
}

func messageContentToAnthropicContent(content types.MessageContent) []anthropic.ContentBlockParamUnion {
	if content.Text != nil && *content.Text != "" {
		return []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(*content.Text)}
	}
	if len(content.Parts) > 0 {
		var blocks []anthropic.ContentBlockParamUnion
		for _, part := range content.Parts {
			switch part.Type {
			case "input_text":
				if part.InputText != nil {
					blocks = append(blocks, anthropic.NewTextBlock(part.InputText.Text))
				}
			case "input_image":
				if part.InputImage != nil && part.InputImage.ImageURL != nil {
					block := imageToAnthropicBlock(*part.InputImage.ImageURL)
					if block.OfImage != nil || block.OfText != nil {
						blocks = append(blocks, block)
					}
				}
			}
		}
		return blocks
	}
	return nil
}

func imageToAnthropicBlock(imageURL string) anthropic.ContentBlockParamUnion {
	if strings.HasPrefix(imageURL, "data:") {
		mediaType, data := parseDataURI(imageURL)
		if mediaType != "" && data != "" {
			switch mediaType {
			case "image/jpeg", "image/png", "image/gif", "image/webp":
				return anthropic.NewImageBlockBase64(mediaType, data)
			}
		}
		return anthropic.ContentBlockParamUnion{}
	}
	return anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: imageURL})
}

func parseDataURI(uri string) (string, string) {
	if !strings.HasPrefix(uri, "data:") {
		return "", ""
	}
	rest := strings.TrimPrefix(uri, "data:")
	parts := strings.SplitN(rest, ",", 2)
	if len(parts) != 2 {
		return "", ""
	}
	if !strings.HasSuffix(parts[0], ";base64") {
		return "", ""
	}
	mediaType := strings.TrimSuffix(parts[0], ";base64")
	return mediaType, parts[1]
}

func reasoningToAnthropicContent(reasoning *types.InputReasoning) []anthropic.ContentBlockParamUnion {
	var content []anthropic.ContentBlockParamUnion
	if len(reasoning.Summary) > 0 {
		var thinkingText string
		for _, s := range reasoning.Summary {
			thinkingText += s.Text + "\n"
		}
		thinkingText = strings.TrimSpace(thinkingText)
		if reasoning.EncryptedContent != nil && *reasoning.EncryptedContent != "" {
			content = append(content, anthropic.NewThinkingBlock(*reasoning.EncryptedContent, thinkingText))
		} else {
			content = append(content, anthropic.NewTextBlock(thinkingText))
		}
	} else if reasoning.EncryptedContent != nil && *reasoning.EncryptedContent != "" {
		content = append(content, anthropic.NewRedactedThinkingBlock(*reasoning.EncryptedContent))
	}
	return content
}

func extractTextContent(content types.MessageContent) string {
	if content.Text != nil {
		return *content.Text
	}
	var parts []string
	for _, part := range content.Parts {
		if part.InputText != nil {
			parts = append(parts, part.InputText.Text)
		}
	}
	return strings.Join(parts, " ")
}

func normalizeMessageOrder(messages []anthropic.MessageParam) []anthropic.MessageParam {
	if len(messages) == 0 {
		return messages
	}
	var result []anthropic.MessageParam
	var lastRole anthropic.MessageParamRole
	for _, msg := range messages {
		if len(result) > 0 && msg.Role == lastRole {
			result[len(result)-1].Content = append(result[len(result)-1].Content, msg.Content...)
		} else {
			result = append(result, msg)
			lastRole = msg.Role
		}
	}
	if len(result) > 0 && result[0].Role == anthropic.MessageParamRoleAssistant {
		placeholder := anthropic.NewUserMessage(anthropic.NewTextBlock("(start of conversation)"))
		result = append([]anthropic.MessageParam{placeholder}, result...)
	}
	if len(result) > 0 && result[len(result)-1].Role == anthropic.MessageParamRoleAssistant {
		placeholder := anthropic.NewUserMessage(anthropic.NewTextBlock("Continue."))
		result = append(result, placeholder)
	}
	return result
}

func toAnthropicTools(tools []types.Tool) []anthropic.ToolUnionParam {
	var result []anthropic.ToolUnionParam
	for _, tool := range tools {
		if tool.Type == "function" && tool.Function != nil {
			inputSchema := anthropic.ToolInputSchemaParam{Type: "object"}
			if tool.Function.Parameters != nil {
				var schema map[string]any
				if err := json.Unmarshal(tool.Function.Parameters, &schema); err == nil {
					inputSchema.Properties = schema["properties"]
					if required, ok := schema["required"].([]any); ok {
						for _, r := range required { if s, ok := r.(string); ok { inputSchema.Required = append(inputSchema.Required, s) } }
					}
				}
			}
			toolParam := anthropic.ToolParam{Name: tool.Function.Name, InputSchema: inputSchema}
			if tool.Function.Description != nil {
				toolParam.Description = anthropic.String(*tool.Function.Description)
			}
			result = append(result, anthropic.ToolUnionParam{OfTool: &toolParam})
		}
	}
	return result
}

func toAnthropicToolChoice(data json.RawMessage) anthropic.ToolChoiceUnionParam {
	var strChoice string
	if err := json.Unmarshal(data, &strChoice); err == nil {
		switch strChoice {
		case "auto":
			return anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{Type: "auto"}}
		case "any":
			return anthropic.ToolChoiceUnionParam{OfAny: &anthropic.ToolChoiceAnyParam{Type: "any"}}
		case "none":
			return anthropic.ToolChoiceUnionParam{OfNone: &anthropic.ToolChoiceNoneParam{Type: "none"}}
		}
	}
	var objChoice struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &objChoice); err == nil && objChoice.Type == "function" {
		return anthropic.ToolChoiceUnionParam{OfTool: &anthropic.ToolChoiceToolParam{Type: "tool", Name: objChoice.Name}}
	}
	return anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{Type: "auto"}}
}

func FromAnthropicResponse(resp *anthropic.Message) *types.Response {
	if resp == nil {
		return nil
	}
	result := &types.Response{
		ID:        string(resp.ID),
		Object:    "response",
		CreatedAt: float64(time.Now().Unix()),
		Model:     string(resp.Model),
		Status:    types.ResponseStatusCompleted,
		Output:    []types.OutputItem{},
	}
	if resp.Usage.InputTokens > 0 || resp.Usage.OutputTokens > 0 {
		result.Usage = &types.Usage{
			InputTokens:  uint64(resp.Usage.InputTokens),
			OutputTokens: uint64(resp.Usage.OutputTokens),
			TotalTokens:  uint64(resp.Usage.InputTokens + resp.Usage.OutputTokens),
		}
		if resp.Usage.CacheCreationInputTokens > 0 {
			result.Usage.CacheCreationInputTokens = uint64(resp.Usage.CacheCreationInputTokens)
		}
		if resp.Usage.CacheReadInputTokens > 0 {
			result.Usage.CacheReadInputTokens = uint64(resp.Usage.CacheReadInputTokens)
		}
	}
	result.Output = fromAnthropicContentBlocks(resp.Content)
	return result
}

func fromAnthropicContentBlocks(content []anthropic.ContentBlockUnion) []types.OutputItem {
	var outputItems []types.OutputItem
	var messageContent []types.OutputContent
	var messageID string
	for _, block := range content {
		switch block := block.AsAny().(type) {
		case anthropic.TextBlock:
			if messageID == "" {
				messageID = generateOutputID("msg_")
			}
			messageContent = append(messageContent, types.OutputContent{
				Type: "output_text",
				OutputText: &types.OutputText{
					Text:        block.Text,
					Annotations: []json.RawMessage{},
				},
			})
		case anthropic.ThinkingBlock:
			if len(messageContent) > 0 {
				outputItems = append(outputItems, types.OutputItem{Type: "message", Message: &types.OutputMessage{ID: messageID, Role: "assistant", Content: messageContent, Status: "completed"}})
				messageContent = nil
				messageID = ""
			}
			outputItems = append(outputItems, types.OutputItem{Type: "reasoning", Reasoning: &types.OutputReasoning{ID: generateOutputID("rs_"), Summary: []types.SummaryText{{Text: block.Thinking, Kind: "summary_text"}}}})
		case anthropic.ToolUseBlock:
			if len(messageContent) > 0 {
				outputItems = append(outputItems, types.OutputItem{Type: "message", Message: &types.OutputMessage{ID: messageID, Role: "assistant", Content: messageContent, Status: "completed"}})
				messageContent = nil
				messageID = ""
			}
			args, _ := json.Marshal(block.Input)
			outputItems = append(outputItems, types.OutputItem{Type: "function_call", FunctionCall: &types.OutputFunctionCall{ID: generateOutputID("fc_"), CallID: block.ID, Name: block.Name, Arguments: string(args), Status: "completed"}})
		case anthropic.RedactedThinkingBlock:
			if len(messageContent) > 0 {
				outputItems = append(outputItems, types.OutputItem{Type: "message", Message: &types.OutputMessage{ID: messageID, Role: "assistant", Content: messageContent, Status: "completed"}})
				messageContent = nil
				messageID = ""
			}
			outputItems = append(outputItems, types.OutputItem{Type: "reasoning", Reasoning: &types.OutputReasoning{ID: generateOutputID("rs_"), Summary: []types.SummaryText{}}})
		}
	}
	if len(messageContent) > 0 {
		outputItems = append(outputItems, types.OutputItem{Type: "message", Message: &types.OutputMessage{ID: messageID, Role: "assistant", Content: messageContent, Status: "completed"}})
	}
	return outputItems
}

func generateOutputID(prefix string) string {
	return prefix + generateShortID()
}

func generateShortID() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	result := make([]byte, 16)
	for i := range result {
		result[i] = chars[i%len(chars)]
	}
	return string(result)
}

func isValidAnthropicReasoningBlob(value string) bool {
	if len(value) < 100 {
		return false
	}
	for _, c := range value {
		if !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '+' && c != '/' && c != '=' {
			return false
		}
	}
	return true
}
