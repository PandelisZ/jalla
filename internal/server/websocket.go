package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// DefaultWebSocketUpgrader provides a default WebSocket upgrader configuration.
var DefaultWebSocketUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// CheckOrigin allows all origins; configure for production
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
	// Enable compression for better performance
	EnableCompression: true,
}

// WebSocketConnection wraps a gorilla websocket connection with utility methods.
type WebSocketConnection struct {
	conn   *websocket.Conn
	logger *slog.Logger
}

// NewWebSocketConnection creates a new WebSocketConnection wrapper.
func NewWebSocketConnection(conn *websocket.Conn, logger *slog.Logger) *WebSocketConnection {
	return &WebSocketConnection{
		conn:   conn,
		logger: logger,
	}
}

// Close closes the WebSocket connection.
func (wsc *WebSocketConnection) Close() error {
	return wsc.conn.Close()
}

// WriteJSON writes a JSON-encoded message to the WebSocket.
func (wsc *WebSocketConnection) WriteJSON(v interface{}) error {
	return wsc.conn.WriteJSON(v)
}

// WriteText writes a text message to the WebSocket.
func (wsc *WebSocketConnection) WriteText(message string) error {
	return wsc.conn.WriteMessage(websocket.TextMessage, []byte(message))
}

// WriteBinary writes a binary message to the WebSocket.
func (wsc *WebSocketConnection) WriteBinary(data []byte) error {
	return wsc.conn.WriteMessage(websocket.BinaryMessage, data)
}

// ReadMessage reads a message from the WebSocket.
// Returns the message type, data, and any error.
func (wsc *WebSocketConnection) ReadMessage() (int, []byte, error) {
	return wsc.conn.ReadMessage()
}

// ReadJSON reads and unmarshals a JSON message from the WebSocket.
func (wsc *WebSocketConnection) ReadJSON(v interface{}) error {
	_, data, err := wsc.conn.ReadMessage()
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Ping sends a ping message to keep the connection alive.
func (wsc *WebSocketConnection) Ping() error {
	return wsc.conn.WriteMessage(websocket.PingMessage, []byte{})
}

// Pong sends a pong message in response to a ping.
func (wsc *WebSocketConnection) Pong(data []byte) error {
	return wsc.conn.WriteMessage(websocket.PongMessage, data)
}

// SetReadDeadline sets the read deadline on the connection.
func (wsc *WebSocketConnection) SetReadDeadline(t time.Time) error {
	return wsc.conn.SetReadDeadline(t)
}

// SetWriteDeadline sets the write deadline on the connection.
func (wsc *WebSocketConnection) SetWriteDeadline(t time.Time) error {
	return wsc.conn.SetWriteDeadline(t)
}

// SetReadLimit sets the maximum size for a message read from the peer.
func (wsc *WebSocketConnection) SetReadLimit(limit int64) {
	wsc.conn.SetReadLimit(limit)
}

// EnablePingHandler sets up a ping handler that responds with pongs.
func (wsc *WebSocketConnection) EnablePingHandler() {
	wsc.conn.SetPingHandler(func(appData string) error {
		return wsc.conn.WriteMessage(websocket.PongMessage, []byte(appData))
	})
}

// EnablePongHandler sets up a pong handler.
func (wsc *WebSocketConnection) EnablePongHandler(handler func(string) error) {
	wsc.conn.SetPongHandler(handler)
}

// EnableCloseHandler sets up a handler for close messages.
func (wsc *WebSocketConnection) EnableCloseHandler(handler func(int, string) error) {
	wsc.conn.SetCloseHandler(handler)
}

// IsCloseError checks if an error is a WebSocket close error with specific codes.
func IsCloseError(err error, codes ...int) bool {
	return websocket.IsCloseError(err, codes...)
}

// IsUnexpectedCloseError checks if an error is an unexpected WebSocket close.
func IsUnexpectedCloseError(err error, expectedCodes ...int) bool {
	return websocket.IsUnexpectedCloseError(err, expectedCodes...)
}

// UpgradeWebSocket upgrades an HTTP request to a WebSocket connection.
// Uses the default upgrader if nil is passed.
func UpgradeWebSocket(w http.ResponseWriter, r *http.Request, upgrader *websocket.Upgrader) (*websocket.Conn, error) {
	if upgrader == nil {
		upgrader = &DefaultWebSocketUpgrader
	}

	headers := make(http.Header)
	// Copy X-Request-ID to headers if present
	if requestID := r.Header.Get("X-Request-ID"); requestID != "" {
		headers.Set("X-Request-ID", requestID)
	}

	return upgrader.Upgrade(w, r, headers)
}

// WebSocketMessage represents a generic WebSocket message structure.
type WebSocketMessage struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// WebSocketError represents an error message sent over WebSocket.
type WebSocketError struct {
	Type   string `json:"type"`
	Status int    `json:"status"`
	Error  struct {
		Code    string  `json:"code"`
		Message string  `json:"message"`
		Param   *string `json:"param,omitempty"`
	} `json:"error"`
}

// SendError sends an error message over the WebSocket connection.
func (wsc *WebSocketConnection) SendError(code string, message string, status int, param *string) error {
	errMsg := WebSocketError{
		Type:   "error",
		Status: status,
	}
	errMsg.Error.Code = code
	errMsg.Error.Message = message
	errMsg.Error.Param = param

	return wsc.WriteJSON(errMsg)
}

// SendEvent sends a typed event over the WebSocket connection.
func (wsc *WebSocketConnection) SendEvent(eventType string, data interface{}) error {
	msg := map[string]interface{}{
		"type": eventType,
	}
	if data != nil {
		msg["data"] = data
	}
	return wsc.WriteJSON(msg)
}

// ReadContext reads a message from the WebSocket with context cancellation support.
func (wsc *WebSocketConnection) ReadContext(ctx context.Context) (int, []byte, error) {
	type result struct {
		msgType int
		data    []byte
		err     error
	}

	ch := make(chan result, 1)

	go func() {
		msgType, data, err := wsc.conn.ReadMessage()
		ch <- result{msgType, data, err}
	}()

	select {
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	case res := <-ch:
		return res.msgType, res.data, res.err
	}
}

// WriteContext writes a message to the WebSocket with context cancellation support.
func (wsc *WebSocketConnection) WriteContext(ctx context.Context, messageType int, data []byte) error {
	type result struct {
		err error
	}

	ch := make(chan result, 1)

	go func() {
		err := wsc.conn.WriteMessage(messageType, data)
		ch <- result{err}
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-ch:
		return res.err
	}
}

// WebSocketConfig provides configuration options for WebSocket connections.
type WebSocketConfig struct {
	// ReadBufferSize is the buffer size for reading.
	ReadBufferSize int
	// WriteBufferSize is the buffer size for writing.
	WriteBufferSize int
	// MaxMessageSize is the maximum allowed message size.
	MaxMessageSize int64
	// PingInterval is the interval between ping messages.
	PingInterval time.Duration
	// PongWait is the timeout for pong responses.
	PongWait time.Duration
	// WriteWait is the timeout for write operations.
	WriteWait time.Duration
}

// DefaultWebSocketConfig returns a default WebSocket configuration.
func DefaultWebSocketConfig() *WebSocketConfig {
	return &WebSocketConfig{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		MaxMessageSize:  512 * 1024, // 512KB
		PingInterval:    30 * time.Second,
		PongWait:        60 * time.Second,
		WriteWait:       10 * time.Second,
	}
}

// NewUpgraderFromConfig creates a WebSocket upgrader from configuration.
func NewUpgraderFromConfig(cfg *WebSocketConfig) *websocket.Upgrader {
	if cfg == nil {
		cfg = DefaultWebSocketConfig()
	}

	return &websocket.Upgrader{
		ReadBufferSize:    cfg.ReadBufferSize,
		WriteBufferSize:   cfg.WriteBufferSize,
		EnableCompression: true,
		CheckOrigin: func(r *http.Request) bool {
			// Allow all origins; configure for production
			return true
		},
	}
}

// WebSocketCloseCodes contains standard WebSocket close codes.
var WebSocketCloseCodes = struct {
	NormalClosure           int
	GoingAway               int
	ProtocolError           int
	UnsupportedData         int
	NoStatusReceived        int
	AbnormalClosure         int
	InvalidFramePayloadData int
	PolicyViolation         int
	MessageTooBig           int
	MandatoryExtension      int
	InternalServerError     int
	TLSHandshake            int
}{
	NormalClosure:           websocket.CloseNormalClosure,
	GoingAway:               websocket.CloseGoingAway,
	ProtocolError:           websocket.CloseProtocolError,
	UnsupportedData:         websocket.CloseUnsupportedData,
	NoStatusReceived:        websocket.CloseNoStatusReceived,
	AbnormalClosure:         websocket.CloseAbnormalClosure,
	InvalidFramePayloadData: websocket.CloseInvalidFramePayloadData,
	PolicyViolation:         websocket.ClosePolicyViolation,
	MessageTooBig:           websocket.CloseMessageTooBig,
	MandatoryExtension:      websocket.CloseMandatoryExtension,
	InternalServerError:     websocket.CloseInternalServerErr,
	TLSHandshake:            websocket.CloseTLSHandshake,
}