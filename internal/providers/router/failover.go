package router

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// FailoverProvider wraps a primary provider with fallback providers.
// It implements the providers.Provider interface.
type FailoverProvider struct {
	primary         providers.Provider
	fallbacks       []providers.Provider
	triggerStatuses []int
	maxAttempts     int
	ttftTimeout     time.Duration
	logger          *slog.Logger
}

// FailoverStats tracks failover statistics.
type FailoverStats struct {
	TotalFailovers   uint64
	SuccessfulFails  uint64
	FailedFailovers  uint64
	TTFTTimeouts     uint64
}

var globalStats FailoverStats

// NewFailoverProvider creates a new failover provider wrapper.
//
// Parameters:
//   - primary: The primary provider to use
//   - fallback: The fallback provider(s) to try on failure
//   - triggerStatuses: HTTP status codes that trigger failover (nil for defaults)
//
// If triggerStatuses is nil, it defaults to [429, 500, 502, 503, 504].
func NewFailoverProvider(
	primary providers.Provider,
	fallbacks []providers.Provider,
	triggerStatuses []int,
	logger *slog.Logger,
) *FailoverProvider {
	if triggerStatuses == nil {
		triggerStatuses = providers.DefaultTriggerStatuses
	}

	if logger == nil {
		logger = slog.Default()
	}

	return &FailoverProvider{
		primary:         primary,
		fallbacks:       fallbacks,
		triggerStatuses: triggerStatuses,
		maxAttempts:     3,
		ttftTimeout:     60 * time.Second,
		logger:          logger.With("component", "failover"),
	}
}

// WithMaxAttempts sets the maximum failover attempts per fallback.
func (f *FailoverProvider) WithMaxAttempts(max int) *FailoverProvider {
	f.maxAttempts = max
	return f
}

// WithTTFTTimeout sets the Time To First Token timeout for streaming.
func (f *FailoverProvider) WithTTFTTimeout(timeout time.Duration) *FailoverProvider {
	f.ttftTimeout = timeout
	return f
}

// Name returns the primary provider's name.
func (f *FailoverProvider) Name() string {
	if f.primary != nil {
		return f.primary.Name()
	}
	return "failover"
}

// Supports returns true if the primary provider supports the model.
func (f *FailoverProvider) Supports(model string) bool {
	if f.primary != nil {
		return f.primary.Supports(model)
	}
	return false
}

// CreateResponse sends a request with failover support.
func (f *FailoverProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	// Try primary first
	resp, err := f.primary.CreateResponse(ctx, req)
	if err == nil {
		return resp, nil
	}

	// Check if error triggers failover
	if !f.shouldFailover(err) {
		return nil, err
	}

	// Try fallbacks
	return f.tryFallbacks(ctx, req, err)
}

// CreateResponseStream sends a streaming request with failover support.
func (f *FailoverProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	// Try primary first
	stream, err := f.primary.CreateResponseStream(ctx, req)
	if err == nil {
		// Wrap stream to monitor TTFT
		return f.wrapStreamWithTTFTCheck(stream, ctx, req), nil
	}

	// Check if error triggers failover
	if !f.shouldFailover(err) {
		return nil, err
	}

	// Try fallbacks
	return f.tryFallbackStream(ctx, req, err)
}

// shouldFailover returns true if the error should trigger failover.
func (f *FailoverProvider) shouldFailover(err error) bool {
	if err == nil {
		return false
	}

	// Check for upstream errors with triggering status codes
	if upstreamErr, ok := err.(*providers.UpstreamError); ok {
		for _, status := range f.triggerStatuses {
			if upstreamErr.StatusCode == status {
				return true
			}
		}
	}

	// Also check wrapped errors
	// This handles cases where the error is wrapped by other libraries
	type statusCoder interface {
		StatusCode() int
	}

	if sc, ok := err.(statusCoder); ok {
		for _, status := range f.triggerStatuses {
			if sc.StatusCode() == status {
				return true
			}
		}
	}

	return false
}

// extractRetryAfter extracts retry-after from error or returns default delay.
func (f *FailoverProvider) extractRetryAfter(err error, defaultDelay time.Duration) time.Duration {
	if upstreamErr, ok := err.(*providers.UpstreamError); ok {
		if upstreamErr.RetryAfterSeconds != nil {
			return time.Duration(*upstreamErr.RetryAfterSeconds) * time.Second
		}
	}

	// Try to extract from HTTP response if available
	type httpError interface {
		HTTPResponse() *http.Response
	}

	if he, ok := err.(httpError); ok {
		if resp := he.HTTPResponse(); resp != nil {
			if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
				if seconds, err := strconv.ParseInt(retryAfter, 10, 64); err == nil {
					return time.Duration(seconds) * time.Second
				}
			}
		}
	}

	return defaultDelay
}

// tryFallbacks attempts to use fallback providers for non-streaming requests.
func (f *FailoverProvider) tryFallbacks(ctx context.Context, req *types.CreateResponseRequest, primaryErr error) (*types.Response, error) {
	atomic.AddUint64(&globalStats.TotalFailovers, 1)

	for i, fallback := range f.fallbacks {
		f.logger.Warn(
			"primary returned triggering error, failing over",
			slog.String("primary", f.primary.Name()),
			slog.String("fallback", fallback.Name()),
			slog.String("model", req.Model),
			slog.Int("fallback_index", i),
		)

		var lastErr = primaryErr
		delay := time.Second

		for attempt := 1; attempt <= f.maxAttempts; attempt++ {
			// Calculate wait time with exponential backoff
			wait := f.extractRetryAfter(lastErr, delay)
			
			f.logger.Info(
				"waiting before failover attempt",
				slog.String("fallback", fallback.Name()),
				slog.Int("attempt", attempt),
				slog.Duration("wait", wait),
			)

			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}

			resp, err := fallback.CreateResponse(ctx, req)
			if err == nil {
				atomic.AddUint64(&globalStats.SuccessfulFails, 1)
				f.logger.Info(
					"failover succeeded",
					slog.String("fallback", fallback.Name()),
					slog.Int("attempt", attempt),
				)
				return resp, nil
			}

			lastErr = err
			delay *= 2 // Exponential backoff: 1s, 2s, 4s

			// Check if we should try another fallback
			if !f.shouldFailover(err) {
				// Non-triggering error, stop trying this fallback
				break
			}
		}

		f.logger.Warn(
			"failover attempts exhausted",
			slog.String("fallback", fallback.Name()),
			slog.String("last_error", lastErr.Error()),
		)
	}

	atomic.AddUint64(&globalStats.FailedFailovers, 1)
	return nil, fmt.Errorf("all failover attempts exhausted: %w", primaryErr)
}

// tryFallbackStream attempts to use fallback providers for streaming requests.
func (f *FailoverProvider) tryFallbackStream(ctx context.Context, req *types.CreateResponseRequest, primaryErr error) (providers.ResponseStream, error) {
	atomic.AddUint64(&globalStats.TotalFailovers, 1)

	for i, fallback := range f.fallbacks {
		f.logger.Warn(
			"primary returned triggering error, failing over stream",
			slog.String("primary", f.primary.Name()),
			slog.String("fallback", fallback.Name()),
			slog.String("model", req.Model),
			slog.Int("fallback_index", i),
		)

		var lastErr = primaryErr
		delay := time.Second

		for attempt := 1; attempt <= f.maxAttempts; attempt++ {
			wait := f.extractRetryAfter(lastErr, delay)

			f.logger.Info(
				"waiting before failover stream attempt",
				slog.String("fallback", fallback.Name()),
				slog.Int("attempt", attempt),
				slog.Duration("wait", wait),
			)

			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}

			stream, err := fallback.CreateResponseStream(ctx, req)
			if err == nil {
				atomic.AddUint64(&globalStats.SuccessfulFails, 1)
				f.logger.Info(
					"failover stream succeeded",
					slog.String("fallback", fallback.Name()),
					slog.Int("attempt", attempt),
				)
				return stream, nil
			}

			lastErr = err
			delay *= 2

			if !f.shouldFailover(err) {
				break
			}
		}

		f.logger.Warn(
			"failover stream attempts exhausted",
			slog.String("fallback", fallback.Name()),
			slog.String("last_error", lastErr.Error()),
		)
	}

	atomic.AddUint64(&globalStats.FailedFailovers, 1)
	return nil, fmt.Errorf("all failover stream attempts exhausted: %w", primaryErr)
}

// wrapStreamWithTTFTCheck wraps a stream to monitor TTFT and trigger failover if needed.
func (f *FailoverProvider) wrapStreamWithTTFTCheck(stream providers.ResponseStream, ctx context.Context, req *types.CreateResponseRequest) providers.ResponseStream {
	return &ttftStreamWrapper{
		stream:      stream,
		provider:    f,
		ctx:         ctx,
		req:         req,
		timeout:     f.ttftTimeout,
		logger:      f.logger,
		firstChunk:  true,
	}
}

// ttftStreamWrapper wraps a stream to implement TTFT failover.
type ttftStreamWrapper struct {
	stream     providers.ResponseStream
	provider   *FailoverProvider
	ctx        context.Context
	req        *types.CreateResponseRequest
	timeout    time.Duration
	logger     *slog.Logger
	firstChunk bool
	done       bool
	mu         struct {
		sync.Mutex
		fallbackStream providers.ResponseStream
	}
}

// Recv implements ResponseStream.Recv with TTFT monitoring.
func (w *ttftStreamWrapper) Recv() (*types.ResponseStreamEvent, error) {
	if w.done {
		return nil, fmt.Errorf("stream closed")
	}

	w.mu.Lock()
	// If we've already switched to a fallback, use that
	if w.mu.fallbackStream != nil {
		w.mu.Unlock()
		return w.mu.fallbackStream.Recv()
	}
	w.mu.Unlock()

	// First chunk - check TTFT
	if w.firstChunk {
		w.firstChunk = false

		done := make(chan struct {
			chunk *types.ResponseStreamEvent
			err   error
		}, 1)

		go func() {
			chunk, err := w.stream.Recv()
			done <- struct {
				chunk *types.ResponseStreamEvent
				err   error
			}{chunk, err}
		}()

		select {
		case result := <-done:
			if result.err != nil {
				w.done = true
				return nil, result.err
			}
			return result.chunk, nil

		case <-time.After(w.timeout):
			// TTFT timeout - trigger failover
			atomic.AddUint64(&globalStats.TTFTTimeouts, 1)
			w.logger.Warn(
				"TTFT timeout, failing over",
				slog.String("primary", w.provider.primary.Name()),
				slog.String("model", w.req.Model),
				slog.Duration("timeout", w.timeout),
			)

			// Try to close the original stream
			_ = w.stream.Close()

			// Try fallbacks
			fallbackStream, err := w.provider.tryFallbackStream(w.ctx, w.req, fmt.Errorf("TTFT timeout"))
			if err != nil {
				w.done = true
				return nil, err
			}

			w.mu.Lock()
			w.mu.fallbackStream = fallbackStream
			w.mu.Unlock()

			// Return first chunk from fallback
			return fallbackStream.Recv()

		case <-w.ctx.Done():
			w.done = true
			return nil, w.ctx.Err()
		}
	}

	// Subsequent chunks - just pass through
	return w.stream.Recv()
}

// Close implements ResponseStream.Close.
func (w *ttftStreamWrapper) Close() error {
	w.done = true
	
	w.mu.Lock()
	if w.mu.fallbackStream != nil {
		w.mu.Unlock()
		return w.mu.fallbackStream.Close()
	}
	w.mu.Unlock()

	return w.stream.Close()
}

// GetFailoverStats returns the global failover statistics.
func GetFailoverStats() FailoverStats {
	return FailoverStats{
		TotalFailovers:  atomic.LoadUint64(&globalStats.TotalFailovers),
		SuccessfulFails: atomic.LoadUint64(&globalStats.SuccessfulFails),
		FailedFailovers: atomic.LoadUint64(&globalStats.FailedFailovers),
		TTFTTimeouts:    atomic.LoadUint64(&globalStats.TTFTTimeouts),
	}
}
