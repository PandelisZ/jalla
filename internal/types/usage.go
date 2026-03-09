package types

// Usage represents token usage information
type Usage struct {
	InputTokens              uint64 `json:"input_tokens"`
	OutputTokens             uint64 `json:"output_tokens"`
	TotalTokens              uint64 `json:"total_tokens"`
	CacheReadInputTokens     uint64 `json:"cache_read_input_tokens,omitempty"`
	CacheCreationInputTokens uint64 `json:"cache_creation_input_tokens,omitempty"`
}
