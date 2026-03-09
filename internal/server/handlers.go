package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/providers/router"
	"github.com/pandelisz/jalla/internal/store"
	"github.com/pandelisz/jalla/internal/types"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// CreateResponseHandler returns an HTTP handler for POST /responses.
func CreateResponseHandler(router *router.Router, respStore store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateResponseRequest

		// Parse request body
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorResponse(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("failed to parse request body: %s", err.Error()))
			return
		}

		// Validate request
		if req.Model == "" {
			writeErrorResponse(w, http.StatusBadRequest, "invalid_request", "model is required")
			return
		}

		ctx := r.Context()

		// Hydrate context from store if previous_response_id is provided
		if req.PreviousResponseID != nil && *req.PreviousResponseID != "" {
			storedTimeline, err := respStore.Get(ctx, *req.PreviousResponseID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					writeErrorResponse(w, http.StatusNotFound, "not_found", fmt.Sprintf("previous_response_id %q not found", *req.PreviousResponseID))
					return
				}
				writeErrorResponse(w, http.StatusInternalServerError, "storage_error", fmt.Sprintf("failed to retrieve stored response: %s", err.Error()))
				return
			}

			// Build the full context timeline
			fullTimeline := store.BuildContextTimeline(&req, storedTimeline)
			req.Input = types.Input{Items: fullTimeline}
		}

		// Check if streaming is requested
		isStreaming := req.Stream != nil && *req.Stream

		if isStreaming {
			handleStreamingResponse(w, r, router, respStore, &req)
		} else {
			handleNonStreamingResponse(w, r, router, respStore, &req)
		}
	}
}

// handleStreamingResponse handles streaming responses using SSE.
func handleStreamingResponse(w http.ResponseWriter, r *http.Request, router *router.Router, respStore store.Store, req *types.CreateResponseRequest) {
	ctx := r.Context()

	// Get streaming response from provider
	stream, err := router.CreateResponseStream(ctx, req)
	if err != nil {
		status := http.StatusInternalServerError
		code := "internal_error"
		message := err.Error()

		// Check for specific error types
		if err == store.ErrNotFound {
			status = http.StatusNotFound
			code = "not_found"
		} else if _, ok := err.(*providers.UpstreamError); ok {
			status = http.StatusBadGateway
			code = "provider_error"
		}

		writeErrorResponse(w, status, code, message)
		return
	}
	defer stream.Close()

	// Create SSE writer
	sse := NewSSEWriter(w)
	if sse == nil {
		writeErrorResponse(w, http.StatusInternalServerError, "internal_error", "streaming not supported")
		return
	}

	// Write SSE headers
	sse.WriteHeaders()

	// Collect events for storage if needed
	var collectedEvents []*types.ResponseStreamEvent
	shouldStore := req.Store != nil && *req.Store

	// Stream events
	for {
		event, err := stream.Recv()
		if err != nil {
			if err == io.EOF {
				// Stream complete
				break
			}
			// Write error as SSE event
			errorData := map[string]interface{}{
				"type": "error",
				"error": map[string]string{
					"code":    "stream_error",
					"message": err.Error(),
				},
			}
			errorJSON, _ := json.Marshal(errorData)
			sse.WriteEvent("error", errorJSON)
			return
		}

		// Collect event for storage
		if shouldStore {
			collectedEvents = append(collectedEvents, event)
		}

		// Serialize and send event
		eventJSON, err := json.Marshal(event)
		if err != nil {
			continue
		}

		eventType := event.Type
		if eventType == "" {
			eventType = "response.event"
		}

		if err := sse.WriteEvent(eventType, eventJSON); err != nil {
			// Client disconnected
			return
		}

		// Check if this is the final event
		if event.Done {
			break
		}
	}

	// Write completion marker
	sse.WriteDone()

	// Store the response if requested
	if shouldStore {
		storeStreamingResponse(ctx, respStore, req.Model, collectedEvents)
	}
}

// handleNonStreamingResponse handles non-streaming responses.
func handleNonStreamingResponse(w http.ResponseWriter, r *http.Request, router *router.Router, respStore store.Store, req *types.CreateResponseRequest) {
	ctx := r.Context()

	// Get response from provider
	resp, err := router.CreateResponse(ctx, req)
	if err != nil {
		status := http.StatusInternalServerError
		code := "internal_error"
		message := err.Error()

		// Check for specific error types
		if err == store.ErrNotFound {
			status = http.StatusNotFound
			code = "not_found"
		} else if upstreamErr, ok := err.(*providers.UpstreamError); ok {
			status = http.StatusBadGateway
			code = "provider_error"
			message = upstreamErr.Message
		}

		writeErrorResponse(w, status, code, message)
		return
	}

	// Generate response ID if not set
	if resp.ID == "" {
		resp.ID = fmt.Sprintf("resp_%s", uuid.New().String())
	}

	// Store the response if requested
	if req.Store != nil && *req.Store {
		timeline := store.ResponseToTimeline(resp)
		if len(timeline) > 0 {
			if err := respStore.Put(ctx, resp.ID, timeline); err != nil {
				// Log error but don't fail the request
				// The response was successfully generated, storage failure is non-critical
			}
		}
	}

	// Return response as JSON
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

// storeStreamingResponse stores a streaming response by aggregating events.
func storeStreamingResponse(ctx context.Context, respStore store.Store, model string, events []*types.ResponseStreamEvent) {
	if len(events) == 0 {
		return
	}

	// Find the final response in the events
	var finalResponse *types.Response
	var responseID string

	for _, event := range events {
		if event.Response != nil {
			finalResponse = event.Response
			if event.Response.ID != "" {
				responseID = event.Response.ID
			}
		}
	}

	// If no response found or no ID, create one
	if responseID == "" {
		responseID = fmt.Sprintf("resp_%s", uuid.New().String())
	}

	// If we have a final response, store its output
	if finalResponse != nil && len(finalResponse.Output) > 0 {
		timeline := store.ResponseToTimeline(finalResponse)
		if len(timeline) > 0 {
			respStore.Put(ctx, responseID, timeline)
		}
	}
}

// writeErrorResponse writes a JSON error response.
func writeErrorResponse(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// ResponsesWebsocketHandler returns an HTTP handler for GET /responses WebSocket upgrade.
func ResponsesWebsocketHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				// Allow all origins for now (configure in production)
				return true
			},
		}

		// Upgrade the HTTP connection to a WebSocket connection
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			// Upgrade already writes the error response
			return
		}
		defer conn.Close()

		// Handle WebSocket connection
		handleWebSocketConnection(conn)
	}
}

// handleWebSocketConnection manages a WebSocket connection.
func handleWebSocketConnection(conn *websocket.Conn) {
	// Simple echo handler for now
	for {
		messageType, message, err := conn.ReadMessage()
		if err != nil {
			// Connection closed or error
			break
		}

		// Echo the message back
		if err := conn.WriteMessage(messageType, message); err != nil {
			break
		}
	}
}

// metricsHandler handles GET /metrics - Prometheus metrics endpoint.
func metricsHandler(w http.ResponseWriter, r *http.Request) {
	// TODO: Implement Prometheus metrics gathering
	// For now, return a placeholder

	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("# Placeholder metrics\n"))
}

// drainHandler handles POST /drain - initiates graceful shutdown.
func (s *Server) drainHandler(w http.ResponseWriter, r *http.Request) {
	// Set draining state
	s.draining = true

	// In a real implementation, this would:
	// 1. Signal all load balancers to stop sending new traffic
	// 2. Wait for active connections to close
	// 3. Respond once draining is complete

	s.Logger.Info("drain endpoint called; server entering draining state")

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("drained"))
}