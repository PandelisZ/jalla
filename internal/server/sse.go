package server

import (
	"fmt"
	"net/http"
	"time"
)

// SSEWriter provides utilities for writing Server-Sent Events.
type SSEWriter struct {
	writer http.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter creates a new SSEWriter from an http.ResponseWriter.
// Returns nil if the writer doesn't support flushing.
func NewSSEWriter(w http.ResponseWriter) *SSEWriter {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil
	}
	return &SSEWriter{writer: w, flusher: flusher}
}

// WriteHeaders sets the appropriate headers for SSE.
func (s *SSEWriter) WriteHeaders() {
	s.writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	s.writer.Header().Set("Cache-Control", "no-cache")
	s.writer.Header().Set("Connection", "keep-alive")
	s.writer.Header().Set("X-Accel-Buffering", "no") // Disable Nginx buffering
	s.writer.WriteHeader(http.StatusOK)
	s.flusher.Flush()
}

// WriteEvent writes an SSE event to the response.
// eventType is the event name (e.g., "response.completed").
// data is the event payload, typically JSON-encoded.
func (s *SSEWriter) WriteEvent(eventType string, data []byte) error {
	// Write event type if provided
	if eventType != "" {
		if _, err := fmt.Fprintf(s.writer, "event: %s\n", eventType); err != nil {
			return err
		}
	}

	// Write data
	if _, err := fmt.Fprintf(s.writer, "data: %s\n\n", string(data)); err != nil {
		return err
	}

	// Flush to ensure the event is sent immediately
	s.flusher.Flush()
	return nil
}

// WriteComment writes a comment line (useful for keep-alive pings).
func (s *SSEWriter) WriteComment(comment string) error {
	if _, err := fmt.Fprintf(s.writer, ": %s\n", comment); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// WriteDone sends the SSE stream termination marker.
func (s *SSEWriter) WriteDone() error {
	if _, err := fmt.Fprint(s.writer, "data: [DONE]\n\n"); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// IsStreamingSupported returns true if the underlying writer supports flushing.
func (s *SSEWriter) IsStreamingSupported() bool {
	return s != nil && s.flusher != nil
}

// KeepAlive sends a periodic comment to keep the connection alive.
// This can be called in a goroutine to prevent connection timeouts.
func (s *SSEWriter) KeepAlive(intervalSeconds int) {
	if s == nil {
		return
	}

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		if err := s.WriteComment("keep-alive"); err != nil {
			// Connection likely closed
			return
		}
	}
}

// StreamSSE starts an SSE stream and returns the SSEWriter.
// The caller is responsible for writing events and handling errors.
func StreamSSE(w http.ResponseWriter) (*SSEWriter, error) {
	sse := NewSSEWriter(w)
	if sse == nil {
		return nil, fmt.Errorf("streaming not supported")
	}

	sse.WriteHeaders()
	return sse, nil
}