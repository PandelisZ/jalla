package openai

// ModelCapability represents the capabilities of a model.
type ModelCapability struct {
	ID                 string
	MaxTokens          int
	SupportsStreaming  bool
	SupportsVision     bool
	SupportsTools      bool
	SupportsReasoning  bool
}

// SupportedModels contains all OpenAI models supported by this provider.
// This list is maintained to track model capabilities and limits.
var SupportedModels = []ModelCapability{
	// GPT-4.1 series
	{ID: "gpt-4.1", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4.1-2025-04-14", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4.1-mini", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4.1-mini-2025-04-14", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4.1-nano", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4.1-nano-2025-04-14", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},

	// GPT-4o series
	{ID: "gpt-4o", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4o-2024-11-20", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4o-2024-08-06", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4o-mini", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4o-mini-2024-07-18", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "chatgpt-4o-latest", MaxTokens: 16384, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},

	// GPT-4 series
	{ID: "gpt-4-turbo", MaxTokens: 4096, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4-turbo-2024-04-09", MaxTokens: 4096, SupportsStreaming: true, SupportsVision: true, SupportsTools: true},
	{ID: "gpt-4-turbo-preview", MaxTokens: 4096, SupportsStreaming: true, SupportsVision: false, SupportsTools: true},
	{ID: "gpt-4-0125-preview", MaxTokens: 4096, SupportsStreaming: true, SupportsVision: false, SupportsTools: true},
	{ID: "gpt-4-1106-preview", MaxTokens: 4096, SupportsStreaming: true, SupportsVision: false, SupportsTools: true},
	{ID: "gpt-4", MaxTokens: 8192, SupportsStreaming: true, SupportsVision: false, SupportsTools: true},
	{ID: "gpt-4-0613", MaxTokens: 8192, SupportsStreaming: true, SupportsVision: false, SupportsTools: true},

	// o1 series (reasoning models)
	{ID: "o1", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
	{ID: "o1-2024-12-17", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
	{ID: "o1-preview", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: false, SupportsTools: false, SupportsReasoning: true},
	{ID: "o1-preview-2024-09-12", MaxTokens: 32768, SupportsStreaming: true, SupportsVision: false, SupportsTools: false, SupportsReasoning: true},
	{ID: "o1-mini", MaxTokens: 65536, SupportsStreaming: true, SupportsVision: false, SupportsTools: true, SupportsReasoning: true},
	{ID: "o1-mini-2024-09-12", MaxTokens: 65536, SupportsStreaming: true, SupportsVision: false, SupportsTools: true, SupportsReasoning: true},

	// o3 series (reasoning models)
	{ID: "o3", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
	{ID: "o3-2025-04-16", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
	{ID: "o3-mini", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: false, SupportsTools: true, SupportsReasoning: true},
	{ID: "o3-mini-2025-01-31", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: false, SupportsTools: true, SupportsReasoning: true},

	// o4 series (reasoning models)
	{ID: "o4-mini", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
	{ID: "o4-mini-2025-04-16", MaxTokens: 100000, SupportsStreaming: true, SupportsVision: true, SupportsTools: true, SupportsReasoning: true},
}

// modelCapabilityMap is a lookup map for fast model capability checks.
var modelCapabilityMap map[string]ModelCapability

func init() {
	modelCapabilityMap = make(map[string]ModelCapability, len(SupportedModels))
	for _, m := range SupportedModels {
		modelCapabilityMap[m.ID] = m
	}
}

// GetModelCapability returns the capability info for a model, or nil if not found.
func GetModelCapability(modelID string) *ModelCapability {
	if cap, ok := modelCapabilityMap[modelID]; ok {
		return &cap
	}
	return nil
}

// IsSupportedModel reports whether the given model ID is in our supported list.
func IsSupportedModel(modelID string) bool {
	_, ok := modelCapabilityMap[modelID]
	return ok
}
