// Package gemini implements the Gemini provider for jalla.
package gemini

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/genai"

	"github.com/pandelisz/jalla/internal/types"
)

// ToGeminiRequest converts a jalla CreateResponseRequest to Gemini's GenerateContentConfig, model name, and contents.
func ToGeminiRequest(req *types.CreateResponseRequest) (*genai.GenerateContentConfig, string, []*genai.Content) {
	config := ToGeminiConfig(req)

	// Extract model name and ensure it has the "models/" prefix
	model := req.Model
	if !strings.HasPrefix(model, "models/") {
		model = "models/" + model
	}

	// Build contents
	contents := ToGeminiContents(req)

	return config, model, contents
}

// ToGeminiContents extracts contents from a CreateResponseRequest.
func ToGeminiContents(req *types.CreateResponseRequest) []*genai.Content {
	if req == nil {
		return nil
	}
	return buildGeminiContents(req.Input)
}

// ToGeminiConfig builds a GenerateContentConfig from a CreateResponseRequest.
func ToGeminiConfig(req *types.CreateResponseRequest) *genai.GenerateContentConfig {
	if req == nil {
		return nil
	}

	config := &genai.GenerateContentConfig{}

	// Set generation parameters
	if req.Temperature != nil {
		temp := float32(*req.Temperature)
		config.Temperature = &temp
	}
	if req.TopP != nil {
		topP := float32(*req.TopP)
		config.TopP = &topP
	}
	if req.MaxOutputTokens != nil {
		config.MaxOutputTokens = int32(*req.MaxOutputTokens)
	}

	// Build system instruction from developer or system messages
	systemContent := extractSystemContent(req.Input.AsItemsLossy())
	if systemContent != "" {
		config.SystemInstruction = genai.NewContentFromText(systemContent, genai.RoleUser)
	}

	// Convert tools
	if len(req.Tools) > 0 {
		config.Tools = ToGeminiTools(req.Tools)
	}

	// Convert tool choice
	if len(req.ToolChoice) > 0 {
		config.ToolConfig = ToGeminiToolChoice(req.ToolChoice)
	}

	return config
}

// extractSystemContent extracts system/developer instructions from input items.
func extractSystemContent(items []types.InputItem) string {
	var systemTexts []string
	for _, item := range items {
		if item.Type == "message" && item.Message != nil {
			if item.Message.Role == types.RoleSystem || item.Message.Role == types.RoleDeveloper {
				text := extractTextFromContent(item.Message.Content)
				if text != "" {
					systemTexts = append(systemTexts, text)
				}
			}
		}
	}
	return strings.Join(systemTexts, "\n")
}

// extractTextFromContent extracts text from MessageContent.
func extractTextFromContent(content types.MessageContent) string {
	if content.Text != nil {
		return *content.Text
	}
	var parts []string
	for _, part := range content.Parts {
		if part.Type == "input_text" && part.InputText != nil {
			parts = append(parts, part.InputText.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// buildGeminiContents converts Input to []*genai.Content.
func buildGeminiContents(input types.Input) []*genai.Content {
	items := input.AsItemsLossy()
	var contents []*genai.Content

	for _, item := range items {
		// Skip system/developer messages as they're handled separately
		if item.Type == "message" && item.Message != nil {
			if item.Message.Role == types.RoleSystem || item.Message.Role == types.RoleDeveloper {
				continue
			}
		}

		content := inputItemToContent(item)
		if content != nil {
			contents = append(contents, content)
		}
	}

	return contents
}

// inputItemToContent converts a single InputItem to genai.Content.
func inputItemToContent(item types.InputItem) *genai.Content {
	switch item.Type {
	case "message":
		if item.Message == nil {
			return nil
		}
		return messageToContent(*item.Message)
	case "function_call":
		if item.FunctionCall == nil {
			return nil
		}
		return functionCallToContent(*item.FunctionCall)
	case "function_call_output":
		if item.FunctionCallOutput == nil {
			return nil
		}
		return functionCallOutputToContent(*item.FunctionCallOutput)
	case "reasoning":
		// Gemini doesn't support reasoning input items, skip them
		return nil
	default:
		return nil
	}
}

// messageToContent converts an InputMessage to genai.Content.
func messageToContent(msg types.InputMessage) *genai.Content {
	role := mapRoleToGemini(msg.Role)
	parts := messageContentToParts(msg.Content)
	if len(parts) == 0 {
		return nil
	}
	return genai.NewContentFromParts(parts, role)
}

// mapRoleToGemini maps jalla roles to Gemini roles.
func mapRoleToGemini(role types.Role) genai.Role {
	switch role {
	case types.RoleUser, types.RoleSystem, types.RoleDeveloper:
		return genai.RoleUser
	case types.RoleAssistant:
		return genai.RoleModel
	default:
		return genai.RoleUser
	}
}

// messageContentToParts converts MessageContent to []genai.Part.
func messageContentToParts(content types.MessageContent) []*genai.Part {
	// Handle simple text content
	if content.Text != nil && *content.Text != "" {
		return []*genai.Part{genai.NewPartFromText(*content.Text)}
	}

	// Handle structured parts
	if len(content.Parts) > 0 {
		var parts []*genai.Part
		for _, part := range content.Parts {
			switch part.Type {
			case "input_text":
				if part.InputText != nil {
					parts = append(parts, genai.NewPartFromText(part.InputText.Text))
				}
			case "input_image":
				if part.InputImage != nil && part.InputImage.ImageURL != nil {
					imagePart := imageToGeminiPart(*part.InputImage.ImageURL)
					if imagePart != nil {
						parts = append(parts, imagePart)
					}
				}
			}
		}
		return parts
	}

	return nil
}

// imageToGeminiPart converts an image URL to a genai.Part.
func imageToGeminiPart(imageURL string) *genai.Part {
	if strings.HasPrefix(imageURL, "data:") {
		// Handle data URI
		mimeType, data := parseDataURI(imageURL)
		if mimeType != "" && data != "" {
			return genai.NewPartFromBytes([]byte(data), mimeType)
		}
		return nil
	}

	// Handle regular URL - use FileData
	mimeType := inferMimeType(imageURL)
	return genai.NewPartFromURI(imageURL, mimeType)
}

// inferMimeType attempts to infer the MIME type from a URL.
func inferMimeType(url string) string {
	lower := strings.ToLower(url)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	default:
		return "image/jpeg" // Default fallback
	}
}

// parseDataURI parses a data URI and returns the MIME type and base64 data.
func parseDataURI(uri string) (string, string) {
	if !strings.HasPrefix(uri, "data:") {
		return "", ""
	}

	rest := strings.TrimPrefix(uri, "data:")
	parts := strings.SplitN(rest, ",", 2)
	if len(parts) != 2 {
		return "", ""
	}

	// Check for base64 encoding
	if !strings.HasSuffix(parts[0], ";base64") {
		return "", ""
	}

	mimeType := strings.TrimSuffix(parts[0], ";base64")
	return mimeType, parts[1]
}

// functionCallToContent converts an InputFunctionCall to genai.Content with FunctionCall part.
func functionCallToContent(fc types.InputFunctionCall) *genai.Content {
	args := make(map[string]any)
	if err := json.Unmarshal([]byte(fc.Arguments), &args); err != nil {
		// If unmarshal fails, store as string in a "raw" key
		args["raw"] = fc.Arguments
	}

	return genai.NewContentFromFunctionCall(fc.Name, args, genai.RoleModel)
}

// functionCallOutputToContent converts an InputFunctionCallOutput to genai.Content with FunctionResponse part.
func functionCallOutputToContent(fco types.InputFunctionCallOutput) *genai.Content {
	response := make(map[string]any)
	if err := json.Unmarshal([]byte(fco.Output), &response); err != nil {
		// If unmarshal fails, store as string
		response["result"] = fco.Output
	}

	return genai.NewContentFromFunctionResponse(fco.CallID, response, genai.RoleUser)
}

// ToGeminiTools converts jalla Tools to Gemini tools.
func ToGeminiTools(tools []types.Tool) []*genai.Tool {
	var result []*genai.Tool
	for _, tool := range tools {
		if tool.Type == "function" && tool.Function != nil {
			genaiTool := functionToolToGemini(*tool.Function)
			if genaiTool != nil {
				result = append(result, genaiTool)
			}
		}
	}
	return result
}

// functionToolToGemini converts a FunctionTool to genai.Tool.
func functionToolToGemini(fn types.FunctionTool) *genai.Tool {
	decl := &genai.FunctionDeclaration{
		Name: fn.Name,
	}

	if fn.Description != nil {
		decl.Description = *fn.Description
	}

	if fn.Parameters != nil {
		decl.Parameters = jsonSchemaToGenaiSchema(fn.Parameters)
	}

	return &genai.Tool{
		FunctionDeclarations: []*genai.FunctionDeclaration{decl},
	}
}

// jsonSchemaToGenaiSchema converts JSON schema (as RawMessage) to genai.Schema.
func jsonSchemaToGenaiSchema(schema json.RawMessage) *genai.Schema {
	var raw map[string]any
	if err := json.Unmarshal(schema, &raw); err != nil {
		return nil
	}

	return mapToSchema(raw)
}

// mapToSchema converts a map to genai.Schema recursively.
func mapToSchema(m map[string]any) *genai.Schema {
	if m == nil {
		return nil
	}

	s := &genai.Schema{}

	// Extract type
	if typeStr, ok := m["type"].(string); ok {
		s.Type = schemaTypeFromString(typeStr)
	}

	// Extract description
	if desc, ok := m["description"].(string); ok {
		s.Description = desc
	}

	// Extract enum
	if enumArr, ok := m["enum"].([]any); ok {
		for _, e := range enumArr {
			if str, ok := e.(string); ok {
				s.Enum = append(s.Enum, str)
			}
		}
	}

	// Extract properties for objects
	if props, ok := m["properties"].(map[string]any); ok {
		s.Properties = make(map[string]*genai.Schema)
		for key, val := range props {
			if propMap, ok := val.(map[string]any); ok {
				s.Properties[key] = mapToSchema(propMap)
			}
		}
	}

	// Extract required fields
	if reqArr, ok := m["required"].([]any); ok {
		for _, r := range reqArr {
			if str, ok := r.(string); ok {
				s.Required = append(s.Required, str)
			}
		}
	}

	// Extract items for arrays
	if items, ok := m["items"].(map[string]any); ok {
		s.Items = mapToSchema(items)
	}

	return s
}

// schemaTypeFromString converts a string type to genai.Type.
func schemaTypeFromString(t string) genai.Type {
	switch t {
	case "string":
		return genai.TypeString
	case "integer":
		return genai.TypeInteger
	case "number":
		return genai.TypeNumber
	case "boolean":
		return genai.TypeBoolean
	case "array":
		return genai.TypeArray
	case "object":
		return genai.TypeObject
	default:
		return genai.TypeUnspecified
	}
}

// ToGeminiToolChoice converts a tool choice JSON to genai.ToolConfig.
func ToGeminiToolChoice(data json.RawMessage) *genai.ToolConfig {
	// Try string first
	var strChoice string
	if err := json.Unmarshal(data, &strChoice); err == nil {
		switch strChoice {
		case "auto":
			return &genai.ToolConfig{
				FunctionCallingConfig: &genai.FunctionCallingConfig{
					Mode: genai.FunctionCallingConfigModeAuto,
				},
			}
		case "any":
			return &genai.ToolConfig{
				FunctionCallingConfig: &genai.FunctionCallingConfig{
					Mode: genai.FunctionCallingConfigModeAny,
				},
			}
		case "none":
			return &genai.ToolConfig{
				FunctionCallingConfig: &genai.FunctionCallingConfig{
					Mode: genai.FunctionCallingConfigModeNone,
				},
			}
		}
	}

	// Try object for function tool choice
	var objChoice struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &objChoice); err == nil && objChoice.Type == "function" {
		return &genai.ToolConfig{
			FunctionCallingConfig: &genai.FunctionCallingConfig{
				Mode:                 genai.FunctionCallingConfigModeAny,
				AllowedFunctionNames: []string{objChoice.Name},
			},
		}
	}

	// Default to auto
	return &genai.ToolConfig{
		FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeAuto,
		},
	}
}

// FromGeminiResponse converts a Gemini GenerateContentResponse to jalla types.Response.
// This is the simple version used by client.go that assumes completed=true.
func FromGeminiResponse(resp *genai.GenerateContentResponse, model string) *types.Response {
	return FromGeminiResponseWithCompletion(resp, model, true)
}

// FromGeminiResponseWithCompletion converts a Gemini GenerateContentResponse to jalla types.Response
// with explicit completion flag.
func FromGeminiResponseWithCompletion(resp *genai.GenerateContentResponse, model string, completed bool) *types.Response {
	if resp == nil {
		return nil
	}

	result := &types.Response{
		ID:        "resp_" + generateShortID(),
		Object:    "response",
		CreatedAt: float64(time.Now().Unix()),
		Model:     model,
		Output:    []types.OutputItem{},
	}

	if completed {
		result.Status = types.ResponseStatusCompleted
	} else {
		result.Status = types.ResponseStatusInProgress
	}

	// Extract usage metadata
	if resp.UsageMetadata != nil {
		result.Usage = &types.Usage{
			InputTokens:  uint64(resp.UsageMetadata.PromptTokenCount),
			OutputTokens: uint64(resp.UsageMetadata.CandidatesTokenCount),
			TotalTokens:  uint64(resp.UsageMetadata.TotalTokenCount),
		}
	}

	// Extract content from candidates
	if len(resp.Candidates) > 0 {
		candidate := resp.Candidates[0]
		if candidate.Content != nil {
			outputItems := extractOutputItemsFromContent(candidate.Content)
			result.Output = outputItems
		}

		// Check for finish reason to determine status
		switch candidate.FinishReason {
		case genai.FinishReasonStop, genai.FinishReasonMaxTokens:
			// Normal completion
		case genai.FinishReasonSafety, genai.FinishReasonRecitation, genai.FinishReasonOther:
			if !completed {
				result.Status = types.ResponseStatusIncomplete
			}
			if len(result.Output) == 0 {
				result.Error = &types.ResponseError{
					Code:    "content_filtered",
					Message: fmt.Sprintf("Content generation stopped: %s", candidate.FinishReason),
				}
				result.Status = types.ResponseStatusFailed
			}
		}
	}

	return result
}

// extractOutputItemsFromContent extracts output items from Gemini Content.
func extractOutputItemsFromContent(content *genai.Content) []types.OutputItem {
	var outputItems []types.OutputItem
	var messageContent []types.OutputContent
	var messageID string

	for _, part := range content.Parts {
		if part == nil {
			continue
		}

		// Handle text content (Text is a string, not *string)
		if part.Text != "" {
			if messageID == "" {
				messageID = generateOutputID("msg_")
			}
			messageContent = append(messageContent, types.OutputContent{
				Type: "output_text",
				OutputText: &types.OutputText{
					Text:        part.Text,
					Annotations: []json.RawMessage{},
				},
			})
		}

		// Handle function calls
		if part.FunctionCall != nil {
			// Flush any pending message content
			if len(messageContent) > 0 {
				outputItems = append(outputItems, types.OutputItem{
					Type: "message",
					Message: &types.OutputMessage{
						ID:      messageID,
						Role:    "assistant",
						Content: messageContent,
						Status:  "completed",
					},
				})
				messageContent = nil
				messageID = ""
			}

			args, _ := json.Marshal(part.FunctionCall.Args)
			fc := &types.OutputFunctionCall{
				ID:        generateOutputID("fc_"),
				CallID:    generateShortID(),
				Name:      part.FunctionCall.Name,
				Arguments: string(args),
				Status:    "completed",
			}
			outputItems = append(outputItems, types.OutputItem{
				Type:         "function_call",
				FunctionCall: fc,
			})
		}

		// Handle inline data (images, etc.) - skip as we don't have a direct mapping
		if part.InlineData != nil {
			// Could be handled as a special output type in the future
		}
	}

	// Flush remaining message content
	if len(messageContent) > 0 {
		outputItems = append(outputItems, types.OutputItem{
			Type: "message",
			Message: &types.OutputMessage{
				ID:      messageID,
				Role:    "assistant",
				Content: messageContent,
				Status:  "completed",
			},
		})
	}

	return outputItems
}

// FromGeminiStreamEvent converts a Gemini streaming response chunk to ResponseStreamEvent.
func FromGeminiStreamEvent(resp *genai.GenerateContentResponse, model string, isDone bool) *types.ResponseStreamEvent {
	event := &types.ResponseStreamEvent{
		Type: "response.output_text.delta",
	}

	if isDone || resp == nil {
		event.Done = true
		return event
	}

	// For streaming, we extract text deltas from the first candidate
	if len(resp.Candidates) > 0 && resp.Candidates[0].Content != nil {
		content := resp.Candidates[0].Content
		var textDelta string

		for _, part := range content.Parts {
			if part != nil && part.Text != "" {
				textDelta += part.Text
			}
		}

		if textDelta != "" {
			event.Delta = json.RawMessage(fmt.Sprintf(`{"text":%q}`, textDelta))
		}

		// Check if this is the final chunk
		switch resp.Candidates[0].FinishReason {
		case genai.FinishReasonStop, genai.FinishReasonMaxTokens:
			event.Done = true
		}
	}

	// Include full response when done
	if event.Done {
		event.Response = FromGeminiResponse(resp, model)
	}

	return event
}

// generateOutputID generates an output ID with the given prefix.
func generateOutputID(prefix string) string {
	return prefix + generateShortID()
}

// generateShortID generates a short random ID.
func generateShortID() string {
	return uuid.Must(uuid.NewRandom()).String()
}
