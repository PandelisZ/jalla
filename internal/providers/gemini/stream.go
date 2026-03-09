// Package gemini implements the Gemini provider for jalla.
package gemini

// Stream handling for the Gemini provider is implemented in the following files:
//
// client.go:
//   - geminiResponseStream struct - wraps genai.GenerateContentResponseIterator
//   - Recv() method - receives next event from the stream
//   - Close() method - closes the stream
//
// transform.go:
//   - FromGeminiStreamEvent(resp, model, isDone) - converts Gemini streaming chunks
//     to jalla's ResponseStreamEvent format
//
// Streaming event types emitted:
//   - "response.output_text.delta" - text delta chunks
//   - "response.completed" - when stream ends
//
// The genai SDK streaming:
//   - GenerateContentStream returns iter.Seq2[*genai.GenerateContentResponse, error]
//   - iter.Next() yields the next response chunk
//   - Stream is complete when iter.Next() returns io.EOF
