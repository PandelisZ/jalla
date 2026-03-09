package router

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/pandelisz/jalla/internal/providers"
	"github.com/pandelisz/jalla/internal/types"
)

// failProvider is a provider that always fails
type failProvider struct {
	name       string
	statusCode int
	retryAfter *int
}

func (f *failProvider) Name() string               { return f.name }
func (f *failProvider) Supports(model string) bool { return true }
func (f *failProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	return nil, &providers.UpstreamError{
		StatusCode:        f.statusCode,
		Message:           "rate limited",
		RetryAfterSeconds: f.retryAfter,
	}
}
func (f *failProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	return nil, &providers.UpstreamError{
		StatusCode:        f.statusCode,
		Message:           "rate limited",
		RetryAfterSeconds: f.retryAfter,
	}
}

// successProvider is a provider that always succeeds
type successProvider struct {
	name     string
	response *types.Response
}

func (s *successProvider) Name() string               { return s.name }
func (s *successProvider) Supports(model string) bool { return true }
func (s *successProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	if s.response != nil {
		return s.response, nil
	}
	return types.NewResponse(req.Model), nil
}
func (s *successProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	return &mockStream{
		chunks: []*types.ResponseStreamEvent{{Delta: []byte(`"success"`)}, {Done: true}},
	}, nil
}

// mixedProvider fails a number of times then succeeds
type mixedProvider struct {
	name         string
	failCount    int
	failStatuses []int
	callCount    int
}

func (m *mixedProvider) Name() string               { return m.name }
func (m *mixedProvider) Supports(model string) bool { return true }
func (m *mixedProvider) CreateResponse(ctx context.Context, req *types.CreateResponseRequest) (*types.Response, error) {
	m.callCount++
	if m.callCount <= m.failCount {
		status := 429
		if len(m.failStatuses) > 0 {
			status = m.failStatuses[m.callCount-1]
		}
		return nil, &providers.UpstreamError{StatusCode: status, Message: "temporarily unavailable"}
	}
	return types.NewResponse(req.Model), nil
}
func (m *mixedProvider) CreateResponseStream(ctx context.Context, req *types.CreateResponseRequest) (providers.ResponseStream, error) {
	return m.CreateResponseStream(ctx, req)
}

func TestNewFailoverProvider(t *testing.T) {
	primary := &successProvider{name: "primary"}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	if fp == nil {
		t.Fatal("FailoverProvider is nil")
	}
	if fp.Name() != "primary" {
		t.Errorf("got name %q, want primary", fp.Name())
	}
}

func TestFailoverProvider_Supports(t *testing.T) {
	primary := &successProvider{name: "primary"}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	if !fp.Supports("gpt-4") {
		t.Error("expected Supports to return true")
	}
}

func TestFailoverProvider_CreateResponse_Success(t *testing.T) {
	primary := &successProvider{name: "primary", response: types.NewResponse("gpt-4")}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	resp, err := fp.CreateResponse(context.Background(), req)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Model != "gpt-4" {
		t.Errorf("got model %q, want gpt-4", resp.Model)
	}
}

func TestFailoverProvider_CreateResponse_Failover(t *testing.T) {
	primary := &failProvider{name: "primary", statusCode: 429}
	fallback := &successProvider{name: "fallback", response: types.NewResponse("gpt-4")}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)
	fp.WithMaxAttempts(1)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	resp, err := fp.CreateResponse(context.Background(), req)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Model != "gpt-4" {
		t.Errorf("got model %q, want gpt-4", resp.Model)
	}
}

func TestFailoverProvider_CreateResponse_NoFailover(t *testing.T) {
	// Primary returns 400, which is NOT a failover trigger
	primary := &failProvider{name: "primary", statusCode: 400}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	_, err := fp.CreateResponse(context.Background(), req)

	if err == nil {
		t.Fatal("expected error")
	}

	// Should be the upstream error, not a failover error
	var upstreamErr *providers.UpstreamError
	if errors.As(err, &upstreamErr) {
		if upstreamErr.StatusCode != 400 {
			t.Errorf("got status %d, want 400", upstreamErr.StatusCode)
		}
	} else {
		t.Errorf("expected UpstreamError, got %T", err)
	}
}

func TestFailoverProvider_CreateResponse_Exhausted(t *testing.T) {
	primary := &failProvider{name: "primary", statusCode: 429}
	fallback := &failProvider{name: "fallback", statusCode: 429}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)
	fp.WithMaxAttempts(1) // Only 1 attempt to speed up test

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	_, err := fp.CreateResponse(context.Background(), req)

	if err == nil {
		t.Fatal("expected error")
	}

	if !contains(err.Error(), "exhausted") {
		t.Errorf("error should indicate exhaustion, got: %v", err)
	}
}

func TestFailoverProvider_CreateResponse_RetryAfter(t *testing.T) {
	retryAfter := 0 // 0 seconds to speed up test
	primary := &failProvider{name: "primary", statusCode: 429, retryAfter: &retryAfter}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	start := time.Now()
	req := &types.CreateResponseRequest{Model: "gpt-4"}
	_, err := fp.CreateResponse(context.Background(), req)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should complete quickly due to retry_after=0
	if elapsed > 100*time.Millisecond {
		t.Errorf("took too long despite retry_after=0: %v", elapsed)
	}
}

func TestFailoverProvider_CreateResponse_MultipleFallbacks(t *testing.T) {
	primary := &failProvider{name: "primary", statusCode: 429}
	fallback1 := &failProvider{name: "fallback1", statusCode: 429}
	fallback2 := &successProvider{name: "fallback2"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback1, fallback2}, nil, logger)
	fp.WithMaxAttempts(1)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	resp, err := fp.CreateResponse(context.Background(), req)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp == nil {
		t.Fatal("expected response")
	}
}

func TestFailoverProvider_CreateResponse_ContextCancellation(t *testing.T) {
	primary := &failProvider{name: "primary", statusCode: 429}
	fallback := &failProvider{name: "fallback", statusCode: 429}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	_, err := fp.CreateResponse(ctx, req)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got: %v", err)
	}
}

func TestFailoverProvider_CustomTriggerStatuses(t *testing.T) {
	// Primary returns 503, which should trigger failover with custom config
	primary := &failProvider{name: "primary", statusCode: 503}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	triggerStatuses := []int{429, 500, 502, 503, 504}
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, triggerStatuses, logger)
	fp.WithMaxAttempts(1)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	resp, err := fp.CreateResponse(context.Background(), req)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp == nil {
		t.Fatal("expected response from fallback")
	}
}

func TestFailoverProvider_CreateResponseStream(t *testing.T) {
	primary := &failProvider{name: "primary", statusCode: 429}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)
	fp.WithMaxAttempts(1)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	stream, err := fp.CreateResponseStream(context.Background(), req)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunk, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv failed: %v", err)
	}
	if string(chunk.Delta) != `"success"` {
		t.Errorf("got delta %q, want success", string(chunk.Delta))
	}
}

func TestGetFailoverStats(t *testing.T) {
	// Reset stats
	globalStats = FailoverStats{}

	primary := &failProvider{name: "primary", statusCode: 429}
	fallback := &successProvider{name: "fallback"}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	fp := NewFailoverProvider(primary, []providers.Provider{fallback}, nil, logger)
	fp.WithMaxAttempts(1)

	req := &types.CreateResponseRequest{Model: "gpt-4"}
	_, _ = fp.CreateResponse(context.Background(), req)

	stats := GetFailoverStats()
	if stats.TotalFailovers != 1 {
		t.Errorf("got %d failovers, want 1", stats.TotalFailovers)
	}
	if stats.SuccessfulFails != 1 {
		t.Errorf("got %d successful fails, want 1", stats.SuccessfulFails)
	}
}
