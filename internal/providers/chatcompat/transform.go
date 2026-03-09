package chatcompat

import (
	"encoding/json"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/pandelisz/jalla/internal/types"
)

// ToChatCompletionRequest converts a jalla CreateResponseRequest to Chat Completions format.
func ToChatCompletionRequest(req *types.CreateResponseRequest) openai.ChatCompletionNewParams {
	params := openai.ChatCompletionNewParams{
		Model: req.Model,
	}

	messages := buildChatMessages(req)
	params.Messages = messages

	if req.Stream != nil && *req.Stream {
		params.StreamOptions = openai.ChatCompletionStreamOptionsParam{
			IncludeUsage: param.NewOpt(true),
		}
	}

	if req.Instructions != nil {
		systemMsg := openai.ChatCompletionMessageParamUnion{
			OfSystem: &openai.ChatCompletionSystemMessageParam{
				Role: "system",
				Content: openai.ChatCompletionSystemMessageParamContentUnion{
					OfString: param.NewOpt(*req.Instructions),
				},
			},
		}
		params.Messages = append([]openai.ChatCompletionMessageParamUnion{systemMsg}, params.Messages...)
	}
	if req.MaxOutputTokens != nil {
		params.MaxTokens = param.NewOpt(int64(*req.MaxOutputTokens))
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

	if len(req.Tools) > 0 {
		params.Tools = toChatCompletionTools(req.Tools)
	}

	if len(req.ToolChoice) > 0 {
		params.ToolChoice = toChatCompletionToolChoice(req.ToolChoice)
	}

	if len(req.Text) > 0 {
		params.ResponseFormat = toChatCompletionResponseFormat(req.Text)
	}

	return params
}

// buildChatMessages converts jalla input items to Chat Completions messages.
func buildChatMessages(req *types.CreateResponseRequest) []openai.ChatCompletionMessageParamUnion {
	var messages []openai.ChatCompletionMessageParamUnion

	items := req.Input.AsItemsLossy()
	if len(items) == 0 && req.Input.Text != nil {
		messages = append(messages, openai.ChatCompletionMessageParamUnion{
			OfUser: &openai.ChatCompletionUserMessageParam{
				Role: "user",
				Content: openai.ChatCompletionUserMessageParamContentUnion{
					OfString: param.NewOpt(*req.Input.Text),
				},
			},
		})
		return messages
	}

	i := 0
	for i < len(items) {
		item := items[i]

		switch item.Type {
		case "message":
			if item.Message != nil {
				msg := toChatCompletionMessage(*item.Message)
				if msg.OfUser != nil || msg.OfAssistant != nil || msg.OfSystem != nil {
					messages = append(messages, msg)
				}
			}
			i++

		case "function_call":
			var toolCalls []openai.ChatCompletionMessageToolCallUnionParam
			var assistantTextParts []string

			for i < len(items) {
				switch items[i].Type {
				case "function_call":
					if items[i].FunctionCall != nil {
						fc := items[i].FunctionCall
						toolCalls = append(toolCalls, openai.ChatCompletionMessageToolCallUnionParam{
							OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
								ID:   fc.CallID,
								Type: "function",
								Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
									Name:      fc.Name,
									Arguments: fc.Arguments,
								},
							},
						})
					}
					i++
				case "message":
					if items[i].Message != nil && items[i].Message.Role == types.RoleAssistant {
						text := items[i].Message.Content.AsText()
						if text != "" {
							assistantTextParts = append(assistantTextParts, text)
						}
						i++
					} else {
						goto doneCollecting
					}
				default:
					goto doneCollecting
				}
			}
		doneCollecting:

			assistantMsg := openai.ChatCompletionMessageParamUnion{
				OfAssistant: &openai.ChatCompletionAssistantMessageParam{
					Role: "assistant",
				},
			}

			if len(assistantTextParts) > 0 {
				content := assistantTextParts[0]
				if len(assistantTextParts) > 1 {
					content = ""
					for j, part := range assistantTextParts {
						if j > 0 {
							content += "\n"
						}
						content += part
					}
				}
				assistantMsg.OfAssistant.Content = openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: param.NewOpt(content),
				}
			} else {
				assistantMsg.OfAssistant.Content = openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: param.NewOpt(""),
				}
			}

			if len(toolCalls) > 0 {
				assistantMsg.OfAssistant.ToolCalls = toolCalls
			}
			messages = append(messages, assistantMsg)

		case "function_call_output":
			if item.FunctionCallOutput != nil {
				fco := item.FunctionCallOutput
				toolMsg := openai.ChatCompletionMessageParamUnion{
					OfTool: &openai.ChatCompletionToolMessageParam{
						Role:       "tool",
						ToolCallID: fco.CallID,
						Content: openai.ChatCompletionToolMessageParamContentUnion{
							OfString: param.NewOpt(fco.Output),
						},
					},
				}
				messages = append(messages, toolMsg)
			}
			i++

		case "reasoning":
			i++
		}
	}

	return messages
}

// toChatCompletionMessage converts a single jalla InputMessage to Chat Completions format.
func toChatCompletionMessage(msg types.InputMessage) openai.ChatCompletionMessageParamUnion {
	role := msg.Role
	text := msg.Content.AsText()

	switch role {
	case types.RoleSystem, types.RoleDeveloper:
		return openai.ChatCompletionMessageParamUnion{
			OfSystem: &openai.ChatCompletionSystemMessageParam{
				Role: "system",
				Content: openai.ChatCompletionSystemMessageParamContentUnion{
					OfString: param.NewOpt(text),
				},
			},
		}
	case types.RoleAssistant:
		return openai.ChatCompletionMessageParamUnion{
			OfAssistant: &openai.ChatCompletionAssistantMessageParam{
				Role: "assistant",
				Content: openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: param.NewOpt(text),
				},
			},
		}
	default:
		return openai.ChatCompletionMessageParamUnion{
			OfUser: &openai.ChatCompletionUserMessageParam{
				Role: "user",
				Content: openai.ChatCompletionUserMessageParamContentUnion{
					OfString: param.NewOpt(text),
				},
			},
		}
	}
}

// toChatCompletionTools converts jalla Tools to Chat Completions tools format.
func toChatCompletionTools(tools []types.Tool) []openai.ChatCompletionToolUnionParam {
	var result []openai.ChatCompletionToolUnionParam
	for _, tool := range tools {
		if tool.Type == "function" && tool.Function != nil {
			fn := openai.FunctionDefinitionParam{
				Name: tool.Function.Name,
			}
			if tool.Function.Description != nil {
				fn.Description = param.NewOpt(*tool.Function.Description)
			}
			if tool.Function.Parameters != nil {
				var params map[string]any
				if err := json.Unmarshal(tool.Function.Parameters, &params); err == nil {
					fn.Parameters = params
				}
			}
			if tool.Function.Strict != nil {
				fn.Strict = param.NewOpt(*tool.Function.Strict)
			}
			result = append(result, openai.ChatCompletionToolUnionParam{
				OfFunction: &openai.ChatCompletionFunctionToolParam{
					Type:     "function",
					Function: fn,
				},
			})
		}
	}
	return result
}

// toChatCompletionToolChoice converts a tool choice JSON to Chat Completions format.
func toChatCompletionToolChoice(data json.RawMessage) openai.ChatCompletionToolChoiceOptionUnionParam {
	var strChoice string
	if err := json.Unmarshal(data, &strChoice); err == nil {
		return openai.ChatCompletionToolChoiceOptionUnionParam{
			OfAuto: param.NewOpt(strChoice),
		}
	}

	var objChoice struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &objChoice); err == nil && objChoice.Type == "function" {
		return openai.ChatCompletionToolChoiceOptionUnionParam{
			OfFunctionToolChoice: &openai.ChatCompletionNamedToolChoiceParam{
				Type: "function",
				Function: openai.ChatCompletionNamedToolChoiceFunctionParam{
					Name: objChoice.Name,
				},
			},
		}
	}

	return openai.ChatCompletionToolChoiceOptionUnionParam{}
}

// toChatCompletionResponseFormat converts jalla text format to Chat Completions response format.
func toChatCompletionResponseFormat(textConfig json.RawMessage) openai.ChatCompletionNewParamsResponseFormatUnion {
	var format struct {
		Format struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Schema      json.RawMessage `json:"schema"`
			Strict      *bool           `json:"strict"`
			Description *string         `json:"description"`
		} `json:"format"`
	}
	if err := json.Unmarshal(textConfig, &format); err != nil {
		return openai.ChatCompletionNewParamsResponseFormatUnion{}
	}

	formatType := format.Format.Type
	switch formatType {
	case "json_schema", "json_object":
		return openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONObject: &openai.ResponseFormatJSONObjectParam{},
		}
	case "text":
		return openai.ChatCompletionNewParamsResponseFormatUnion{
			OfText: &openai.ResponseFormatTextParam{},
		}
	}

	return openai.ChatCompletionNewParamsResponseFormatUnion{}
}

// FromChatCompletionResponse converts a Chat Completions response to jalla types.Response.
func FromChatCompletionResponse(resp *openai.ChatCompletion) *types.Response {
	if resp == nil {
		return nil
	}

	result := &types.Response{
		ID:        resp.ID,
		Object:    "response",
		CreatedAt: float64(resp.Created),
		Model:     resp.Model,
		Status:    types.ResponseStatusCompleted,
		Output:    []types.OutputItem{},
	}

	if resp.Usage.TotalTokens > 0 {
		result.Usage = &types.Usage{
			InputTokens:  uint64(resp.Usage.PromptTokens),
			OutputTokens: uint64(resp.Usage.CompletionTokens),
			TotalTokens:  uint64(resp.Usage.TotalTokens),
		}
		if resp.Usage.PromptTokensDetails.CachedTokens > 0 {
			result.Usage.CacheReadInputTokens = uint64(resp.Usage.PromptTokensDetails.CachedTokens)
		}
	}

	for _, choice := range resp.Choices {
		// Extract reasoning if present
		if reasoningText := extractReasoningContent(choice.Message); reasoningText != "" {
			result.Output = append(result.Output, types.OutputItem{
				Type: "reasoning",
				Reasoning: &types.OutputReasoning{
					ID: generateOutputID("rs_"),
					Summary: []types.SummaryText{
						{Text: reasoningText, Kind: "summary_text"},
					},
				},
			})
		}

		// Process tool calls (regardless of text content)
		for _, tc := range choice.Message.ToolCalls {
			if tc.Type == "function" {
				result.Output = append(result.Output, types.OutputItem{
					Type: "function_call",
					FunctionCall: &types.OutputFunctionCall{
						ID:        generateOutputID("fc_"),
						CallID:    tc.ID,
						Name:      tc.Function.Name,
						Arguments: tc.Function.Arguments,
						Status:    "completed",
					},
				})
			}
		}

		// Process text content
		if choice.Message.Content != "" {
			result.Output = append(result.Output, types.OutputItem{
				Type: "message",
				Message: &types.OutputMessage{
					ID:   generateOutputID("msg_"),
					Role: "assistant",
					Content: []types.OutputContent{
						{
							Type: "output_text",
							OutputText: &types.OutputText{
								Text:        choice.Message.Content,
								Annotations: []json.RawMessage{},
							},
						},
					},
					Status: "completed",
				},
			})
		}
	}

	return result
}

// extractReasoningContent extracts reasoning content from a message if present.
func extractReasoningContent(msg openai.ChatCompletionMessage) string {
	msgJSON, _ := json.Marshal(msg)
	var msgMap map[string]any
	if err := json.Unmarshal(msgJSON, &msgMap); err == nil {
		if reasoning, ok := msgMap["reasoning_content"].(string); ok && reasoning != "" {
			return reasoning
		}
		if reasoning, ok := msgMap["reasoning"].(map[string]any); ok {
			if content, ok := reasoning["content"].(string); ok {
				return content
			}
		}
	}
	return ""
}

// generateOutputID generates a unique ID with the given prefix.
func generateOutputID(prefix string) string {
	return prefix + generateShortID()
}

// generateShortID generates a short random ID.
func generateShortID() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	result := make([]byte, 16)
	for i := range result {
		result[i] = chars[i%len(chars)]
	}
	return string(result)
}
