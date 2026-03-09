package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/pandelisz/jalla/internal/types"
)

// createTestTimeline creates a sample timeline for testing
func createTestTimeline() Timeline {
	return Timeline{
		{
			Type: "message",
			Message: &types.InputMessage{
				Role:    types.RoleUser,
				Content: types.MessageContent{Text: strPtr("Hello")},
			},
		},
		{
			Type: "message",
			Message: &types.InputMessage{
				Role:    types.RoleAssistant,
				Content: types.MessageContent{Text: strPtr("Hi there!")},
			},
		},
		{
			Type: "function_call",
			FunctionCall: &types.InputFunctionCall{
				CallID:    "fc_123",
				Name:      "get_weather",
				Arguments: `{"location": "NYC"}`,
			},
		},
	}
}

func strPtr(s string) *string {
	return &s
}

func TestMemoryStore_GetPut(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	// Test Put
	items := createTestTimeline()
	if err := store.Put(ctx, "resp_test123", items); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	// Test Get
	got, err := store.Get(ctx, "resp_test123")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	if len(got) != len(items) {
		t.Errorf("Expected %d items, got %d", len(items), len(got))
	}

	// Test that we got a clone (modifying result shouldn't affect store)
	if len(got) > 0 {
		got[0].Type = "modified"
	}

	// Verify original is unchanged
	got2, _ := store.Get(ctx, "resp_test123")
	if got2[0].Type == "modified" {
		t.Error("Store returned reference instead of clone")
	}
}

func TestMemoryStore_GetNotFound(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	_, err := store.Get(ctx, "resp_nonexistent")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Expected ErrNotFound, got %v", err)
	}
}

func TestMemoryStore_Exists(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	// Initially should not exist
	exists, err := store.Exists(ctx, "resp_test")
	if err != nil {
		t.Fatalf("Exists failed: %v", err)
	}
	if exists {
		t.Error("Expected item to not exist")
	}

	// After Put, should exist
	items := createTestTimeline()
	store.Put(ctx, "resp_test", items)

	exists, err = store.Exists(ctx, "resp_test")
	if err != nil {
		t.Fatalf("Exists failed: %v", err)
	}
	if !exists {
		t.Error("Expected item to exist")
	}
}

func TestMemoryStore_Delete(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	// Create and delete
	items := createTestTimeline()
	store.Put(ctx, "resp_delete", items)

	if err := store.Delete(ctx, "resp_delete"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	// Should not exist after delete
	_, err := store.Get(ctx, "resp_delete")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Expected ErrNotFound after delete, got %v", err)
	}
}

func TestMemoryStore_Eviction(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(WithMaxEntries(3))

	// Add 3 items
	items := createTestTimeline()
	store.Put(ctx, "resp_1", items)
	store.Put(ctx, "resp_2", items)
	store.Put(ctx, "resp_3", items)

	// Add 4th item - should evict oldest (resp_1)
	store.Put(ctx, "resp_4", items)

	_, err := store.Get(ctx, "resp_1")
	if !errors.Is(err, ErrNotFound) {
		t.Error("Expected resp_1 to be evicted")
	}

	// resp_2 and resp_3 should still exist
	if _, err := store.Get(ctx, "resp_2"); err != nil {
		t.Errorf("resp_2 should still exist: %v", err)
	}
	if _, err := store.Get(ctx, "resp_3"); err != nil {
		t.Errorf("resp_3 should still exist: %v", err)
	}
}

func TestMemoryStore_TTL(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(WithTTL(1), WithBackgroundCleanup(true))
	defer store.StopCleanup()

	items := createTestTimeline()
	store.Put(ctx, "resp_ttl", items)

	// Should exist immediately
	exists, _ := store.Exists(ctx, "resp_ttl")
	if !exists {
		t.Error("Item should exist immediately after Put")
	}

	// Wait for expiration
	time.Sleep(2 * time.Second)

	// Manually trigger cleanup
	store.CleanupExpired()

	// Should be expired now
	exists, _ = store.Exists(ctx, "resp_ttl")
	if exists {
		t.Error("Item should be expired after TTL")
	}
}

func TestMemoryStore_Overwrite(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	items1 := createTestTimeline()
	items2 := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("New")}}},
	}

	store.Put(ctx, "resp_overwrite", items1)
	store.Put(ctx, "resp_overwrite", items2)

	got, err := store.Get(ctx, "resp_overwrite")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	if len(got) != 1 {
		t.Errorf("Expected 1 item after overwrite, got %d", len(got))
	}
}

func TestMemoryStore_InvalidID(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	items := createTestTimeline()

	// Empty ID
	err := store.Put(ctx, "", items)
	if !errors.Is(err, ErrInvalidID) {
		t.Errorf("Expected ErrInvalidID for empty ID, got %v", err)
	}

	// ID without resp_ prefix
	err = store.Put(ctx, "invalid_id", items)
	if !errors.Is(err, ErrInvalidID) {
		t.Errorf("Expected ErrInvalidID for invalid prefix, got %v", err)
	}
}

func TestMemoryStore_Stats(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	// Empty store stats
	stats := store.GetStats()
	if stats.TotalEntries != 0 {
		t.Errorf("Expected 0 entries, got %d", stats.TotalEntries)
	}

	// Add items
	items := createTestTimeline()
	store.Put(ctx, "resp_1", items)
	store.Put(ctx, "resp_2", items)

	stats = store.GetStats()
	if stats.TotalEntries != 2 {
		t.Errorf("Expected 2 entries, got %d", stats.TotalEntries)
	}
	if stats.TotalSize == 0 {
		t.Error("Expected non-zero size estimate")
	}
}

func TestResponseToTimeline(t *testing.T) {
	resp := &types.Response{
		ID:     "resp_test",
		Output: []types.OutputItem{
			{Type: "message", Message: &types.OutputMessage{Role: "assistant", Content: []types.OutputContent{{Type: "output_text", OutputText: &types.OutputText{Text: "Hello"}}}}},
			{Type: "function_call", FunctionCall: &types.OutputFunctionCall{ID: "fc_1", CallID: "fc_1", Name: "test", Arguments: `{}`}},
		},
	}

	timeline := ResponseToTimeline(resp)
	if len(timeline) != 2 {
		t.Errorf("Expected 2 items, got %d", len(timeline))
	}

	// Check message conversion
	if timeline[0].Type != "message" {
		t.Errorf("Expected first item to be message, got %s", timeline[0].Type)
	}

	// Check function call conversion
	if timeline[1].Type != "function_call" {
		t.Errorf("Expected second item to be function_call, got %s", timeline[1].Type)
	}
}

func TestMergeTimelines(t *testing.T) {
	t1 := Timeline{{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}}}
	t2 := Timeline{{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}}}
	t3 := Timeline{{Type: "function_call"}}

	merged := MergeTimelines(t1, t2, t3)
	if len(merged) != 3 {
		t.Errorf("Expected 3 items, got %d", len(merged))
	}
}

func TestBuildContextTimeline(t *testing.T) {
	stored := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Previous")}}},
	}

	req := &types.CreateResponseRequest{
		Input: types.Input{Items: []types.InputItem{
			{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("New")}}},
		}},
	}

	result := BuildContextTimeline(req, stored)
	if len(result) != 2 {
		t.Errorf("Expected 2 items, got %d", len(result))
	}
}

func TestCloneTimeline(t *testing.T) {
	original := createTestTimeline()
	clone := CloneTimeline(original)

	if len(clone) != len(original) {
		t.Fatal("Clone length mismatch")
	}

	// Modify clone
	clone[0].Type = "modified"

	// Original should be unchanged
	if original[0].Type == "modified" {
		t.Error("Clone was not deep - original was modified")
	}
}

func TestValidateTimeline(t *testing.T) {
	// Valid timeline
	valid := createTestTimeline()
	if err := ValidateTimeline(valid); err != nil {
		t.Errorf("Valid timeline failed validation: %v", err)
	}

	// Invalid: message with nil Message
	invalid := Timeline{{Type: "message", Message: nil}}
	if err := ValidateTimeline(invalid); err == nil {
		t.Error("Expected validation error for nil Message")
	}

	// Invalid: function_call with empty call_id
	invalid = Timeline{{Type: "function_call", FunctionCall: &types.InputFunctionCall{Name: "test"}}}
	if err := ValidateTimeline(invalid); err == nil {
		t.Error("Expected validation error for empty call_id")
	}

	// Invalid: unknown type
	invalid = Timeline{{Type: "unknown"}}
	if err := ValidateTimeline(invalid); err == nil {
		t.Error("Expected validation error for unknown type")
	}
}

func TestContainsFunctionCalls(t *testing.T) {
	withFC := Timeline{
		{Type: "message"},
		{Type: "function_call"},
	}
	if !ContainsFunctionCalls(withFC) {
		t.Error("Expected ContainsFunctionCalls to return true")
	}

	withoutFC := Timeline{
		{Type: "message"},
		{Type: "message"},
	}
	if ContainsFunctionCalls(withoutFC) {
		t.Error("Expected ContainsFunctionCalls to return false")
	}
}

func TestGetPendingFunctionCalls(t *testing.T) {
	timeline := Timeline{
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_2"}},
		{Type: "function_call_output", FunctionCallOutput: &types.InputFunctionCallOutput{CallID: "fc_1"}},
	}

	pending := GetPendingFunctionCalls(timeline)
	if len(pending) != 1 {
		t.Errorf("Expected 1 pending call, got %d", len(pending))
	}

	if pending[0].FunctionCall.CallID != "fc_2" {
		t.Errorf("Expected fc_2 to be pending, got %s", pending[0].FunctionCall.CallID)
	}
}

func TestTruncateTimeline(t *testing.T) {
	timeline := Timeline{
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
	}

	truncated := TruncateTimeline(timeline, 3)
	if len(truncated) != 3 {
		t.Errorf("Expected 3 items, got %d", len(truncated))
	}

	// Should keep last 3 (most recent)
	truncated = TruncateTimeline(timeline, 10)
	if len(truncated) != 5 {
		t.Errorf("Expected 5 items (within limit), got %d", len(truncated))
	}
}

func TestFilterMessagesByRole(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "function_call"},
	}

	userMsgs := FilterMessagesByRole(timeline, types.RoleUser)
	if len(userMsgs) != 2 {
		t.Errorf("Expected 2 user messages, got %d", len(userMsgs))
	}
}

func TestCountItemsByType(t *testing.T) {
	timeline := Timeline{
		{Type: "message"},
		{Type: "message"},
		{Type: "function_call"},
		{Type: "reasoning"},
	}

	counts := CountItemsByType(timeline)
	if counts["message"] != 2 {
		t.Errorf("Expected 2 messages, got %d", counts["message"])
	}
	if counts["function_call"] != 1 {
		t.Errorf("Expected 1 function_call, got %d", counts["function_call"])
	}
	if counts["reasoning"] != 1 {
		t.Errorf("Expected 1 reasoning, got %d", counts["reasoning"])
	}
}

func TestExtractMessageTexts(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("World")}}},
		{Type: "function_call"},
	}

	texts := ExtractMessageTexts(timeline)
	if len(texts) != 2 {
		t.Errorf("Expected 2 texts, got %d", len(texts))
	}
	if texts[0] != "Hello" || texts[1] != "World" {
		t.Errorf("Unexpected texts: %v", texts)
	}
}

func TestValidateID(t *testing.T) {
	if err := ValidateID("resp_valid_id"); err != nil {
		t.Errorf("Expected valid ID to pass: %v", err)
	}

	if err := ValidateID(""); !errors.Is(err, ErrInvalidID) {
		t.Errorf("Expected ErrInvalidID for empty string, got %v", err)
	}

	if err := ValidateID("invalid_id"); !errors.Is(err, ErrInvalidID) {
		t.Errorf("Expected ErrInvalidID for missing prefix, got %v", err)
	}
}

func TestTimelineStats(t *testing.T) {
	timeline := createTestTimeline()
	stats := GetTimelineStats(timeline)

	if stats.TotalItems != 3 {
		t.Errorf("Expected 3 total items, got %d", stats.TotalItems)
	}
	if stats.MessageItems != 2 {
		t.Errorf("Expected 2 messages, got %d", stats.MessageItems)
	}
	if stats.FunctionCallItems != 1 {
		t.Errorf("Expected 1 function call, got %d", stats.FunctionCallItems)
	}
	if stats.EstimatedSizeBytes == 0 {
		t.Error("Expected non-zero size estimate")
	}
}

func TestCreateHelperFunctions(t *testing.T) {
	msg := CreateUserMessage("test")
	if msg.Type != "message" || msg.Message == nil || msg.Message.Role != types.RoleUser {
		t.Error("CreateUserMessage failed")
	}

	msg = CreateAssistantMessage("test")
	if msg.Type != "message" || msg.Message == nil || msg.Message.Role != types.RoleAssistant {
		t.Error("CreateAssistantMessage failed")
	}

	msg = CreateSystemMessage("test")
	if msg.Type != "message" || msg.Message == nil || msg.Message.Role != types.RoleSystem {
		t.Error("CreateSystemMessage failed")
	}

	fc := CreateFunctionCall("fc_1", "test_func", `{}`)
	if fc.Type != "function_call" || fc.FunctionCall == nil {
		t.Error("CreateFunctionCall failed")
	}

	fco := CreateFunctionCallOutput("fc_1", "result")
	if fco.Type != "function_call_output" || fco.FunctionCallOutput == nil {
		t.Error("CreateFunctionCallOutput failed")
	}
}

func TestConfig(t *testing.T) {
	// Test valid memory config
	config := StoreConfig{
		Backend:    BackendMemory,
		MaxEntries: 100,
	}
	if err := config.Validate(); err != nil {
		t.Errorf("Valid config failed: %v", err)
	}

	// Test invalid backend
	config.Backend = "invalid"
	if err := config.Validate(); !errors.Is(err, ErrInvalidBackend) {
		t.Errorf("Expected ErrInvalidBackend, got %v", err)
	}

	// Test missing Redis URL
	config.Backend = BackendRedis
	if err := config.Validate(); !errors.Is(err, ErrMissingRedisURL) {
		t.Errorf("Expected ErrMissingRedisURL, got %v", err)
	}

	// Test negative TTL
	config = StoreConfig{Backend: BackendMemory, TTL: -1}
	if err := config.Validate(); !errors.Is(err, ErrNegativeTTL) {
		t.Errorf("Expected ErrNegativeTTL, got %v", err)
	}
}

func TestNewStore(t *testing.T) {
	// Memory store
	config := StoreConfig{Backend: BackendMemory}
	store, err := NewStore(config)
	if err != nil {
		t.Fatalf("NewStore memory failed: %v", err)
	}
	if _, ok := store.(*MemoryStore); !ok {
		t.Error("Expected MemoryStore")
	}

	// Invalid backend
	config.Backend = "invalid"
	_, err = NewStore(config)
	if err == nil {
		t.Error("Expected error for invalid backend")
	}
}

func TestIsValidBackend(t *testing.T) {
	if !IsValidBackend(BackendMemory) {
		t.Error("BackendMemory should be valid")
	}
	if !IsValidBackend(BackendRedis) {
		t.Error("BackendRedis should be valid")
	}
	if IsValidBackend("invalid") {
		t.Error("'invalid' should not be valid")
	}
}

func TestAvailableBackends(t *testing.T) {
	backends := AvailableBackends()
	if len(backends) != 3 {
		t.Errorf("Expected 3 backends, got %d", len(backends))
	}
}

func TestCreateTestStore(t *testing.T) {
	store := CreateTestStore()
	if store == nil {
		t.Error("CreateTestStore returned nil")
	}

	ctx := context.Background()
	items := createTestTimeline()
	if err := store.Put(ctx, "resp_test", items); err != nil {
		t.Errorf("Test store Put failed: %v", err)
	}
}

func TestMemoryStoreSnapshot(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	items := createTestTimeline()
	store.Put(ctx, "resp_snap1", items)
	store.Put(ctx, "resp_snap2", items)

	snapshot := store.Snapshot()
	if len(snapshot.Entries) != 2 {
		t.Errorf("Expected 2 entries in snapshot, got %d", len(snapshot.Entries))
	}
	if snapshot.Config.MaxEntries != DefaultMemoryMaxEntries {
		t.Errorf("Unexpected max entries in config: %d", snapshot.Config.MaxEntries)
	}
}

func TestMemoryStore_LenAndIsFull(t *testing.T) {
	store := NewMemoryStore(WithMaxEntries(2))
	ctx := context.Background()

	if store.Len() != 0 {
		t.Errorf("Expected len 0, got %d", store.Len())
	}
	if store.IsFull() {
		t.Error("New store should not be full")
	}

	items := createTestTimeline()
	store.Put(ctx, "resp_1", items)
	store.Put(ctx, "resp_2", items)

	if store.Len() != 2 {
		t.Errorf("Expected len 2, got %d", store.Len())
	}
	if !store.IsFull() {
		t.Error("Store with 2/2 entries should be full")
	}
}

func TestMemoryStore_Clear(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	items := createTestTimeline()

	store.Put(ctx, "resp_1", items)
	store.Put(ctx, "resp_2", items)

	store.Clear()

	if store.Len() != 0 {
		t.Errorf("Expected len 0 after Clear, got %d", store.Len())
	}
}

func TestMemoryStore_Keys(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	items := createTestTimeline()

	store.Put(ctx, "resp_a", items)
	store.Put(ctx, "resp_b", items)

	keys := store.Keys()
	if len(keys) != 2 {
		t.Errorf("Expected 2 keys, got %d", len(keys))
	}
}

func TestMemoryStore_SetMaxEntries(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(WithMaxEntries(5))
	items := createTestTimeline()

	// Add 5 items
	for i := 0; i < 5; i++ {
		store.Put(ctx, fmt.Sprintf("resp_%d", i), items)
	}

	// Reduce to 3
	if err := store.SetMaxEntries(3); err != nil {
		t.Fatalf("SetMaxEntries failed: %v", err)
	}

	if store.Len() != 3 {
		t.Errorf("Expected 3 entries after reduction, got %d", store.Len())
	}
}

func TestMemoryStore_ContextCancellation(t *testing.T) {
	store := NewMemoryStore()
	items := createTestTimeline()

	// Context cancellation doesn't affect memory store operations
	// since they're synchronous, but we verify they work with contexts
	ctx := context.Background()
	if err := store.Put(ctx, "resp_test", items); err != nil {
		t.Errorf("Put with background context failed: %v", err)
	}

	// Test with cancelled context - memory store doesn't check context
	// since operations are fast and synchronous
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	// Memory store operations should still succeed since they don't do I/O
	_, err := store.Get(cancelledCtx, "resp_test")
	if err != nil {
		t.Errorf("Memory store should not be affected by cancelled context: %v", err)
	}
}

func TestMemoryStore_Close(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	items := createTestTimeline()

	store.Put(ctx, "resp_test", items)
	if err := store.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// After close, operations should fail
	_, err := store.Get(ctx, "resp_test")
	if !errors.Is(err, ErrMemoryStoreClosed) {
		t.Errorf("Expected ErrMemoryStoreClosed, got %v", err)
	}
}

func TestDedupTimeline(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}},
	}

	deduped := DedupTimeline(timeline)
	if len(deduped) != 3 {
		t.Errorf("Expected 3 items after dedup, got %d", len(deduped))
	}
}

func TestPartitionTimeline(t *testing.T) {
	timeline := Timeline{
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
		{Type: "message"},
	}

	chunks := PartitionTimeline(timeline, 2)
	if len(chunks) != 3 {
		t.Errorf("Expected 3 chunks, got %d", len(chunks))
	}
	if len(chunks[0]) != 2 || len(chunks[1]) != 2 || len(chunks[2]) != 1 {
		t.Error("Unexpected chunk sizes")
	}

	// Edge cases
	chunks = PartitionTimeline(timeline, 0)
	if len(chunks) != 1 {
		t.Errorf("Expected 1 chunk for size 0, got %d", len(chunks))
	}

	chunks = PartitionTimeline(nil, 2)
	if chunks != nil {
		t.Error("Expected nil for nil timeline")
	}
}

func TestFindFirstItemAndLastItem(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "function_call"},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}},
	}

	first := FindFirstItem(timeline, func(item types.InputItem) bool {
		return item.Type == "message"
	})
	if first == nil || first.Message.Role != types.RoleUser {
		t.Error("FindFirstItem failed")
	}

	last := FindLastItem(timeline, func(item types.InputItem) bool {
		return item.Type == "message"
	})
	if last == nil || last.Message.Role != types.RoleAssistant {
		t.Error("FindLastItem failed")
	}

	// Not found
	notFound := FindFirstItem(timeline, func(item types.InputItem) bool {
		return item.Type == "reasoning"
	})
	if notFound != nil {
		t.Error("Expected nil for not found")
	}
}

func TestGetLastUserMessageAndAssistantMessage(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("First")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("Middle")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Last user")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("Last assistant")}}},
	}

	lastUser := GetLastUserMessage(timeline)
	if lastUser == nil || *lastUser.Message.Content.Text != "Last user" {
		t.Error("GetLastUserMessage failed")
	}

	lastAssistant := GetLastAssistantMessage(timeline)
	if lastAssistant == nil || *lastAssistant.Message.Content.Text != "Last assistant" {
		t.Error("GetLastAssistantMessage failed")
	}
}

func TestContainsRole(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "function_call"},
	}

	if !ContainsRole(timeline, types.RoleUser) {
		t.Error("Should contain user role")
	}
	if ContainsRole(timeline, types.RoleAssistant) {
		t.Error("Should not contain assistant role")
	}
}

func TestUpdateSystemMessage(t *testing.T) {
	// Update existing system message
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleSystem, Content: types.MessageContent{Text: strPtr("Old")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}

	updated := UpdateSystemMessage(timeline, "New")
	first := updated[0]
	if first.Message == nil || *first.Message.Content.Text != "New" {
		t.Error("UpdateSystemMessage failed to update existing")
	}

	// Add new system message
	timeline = Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}
	updated = UpdateSystemMessage(timeline, "System")
	if updated[0].Message.Role != types.RoleSystem {
		t.Error("UpdateSystemMessage failed to add new")
	}
}

func TestPrependSystemMessage(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}

	prepended := PrependSystemMessage(timeline, "System")
	if prepended[0].Message.Role != types.RoleSystem {
		t.Error("PrependSystemMessage failed")
	}

	// Should not add duplicate
	prepended2 := PrependSystemMessage(prepended, "Another")
	if len(prepended2) != 2 {
		t.Errorf("Should not add duplicate system message, got %d items", len(prepended2))
	}
}

func TestNormalizeRole(t *testing.T) {
	tests := []struct {
		input    string
		expected types.Role
	}{
		{"user", types.RoleUser},
		{"assistant", types.RoleAssistant},
		{"system", types.RoleSystem},
		{"developer", types.RoleDeveloper},
		{"unknown", types.RoleUser},
	}

	for _, tc := range tests {
		result := NormalizeRole(tc.input)
		if result != tc.expected {
			t.Errorf("NormalizeRole(%q) = %q, want %q", tc.input, result, tc.expected)
		}
	}
}

func TestIsValidRole(t *testing.T) {
	if !IsValidRole("user") {
		t.Error("'user' should be valid")
	}
	if !IsValidRole("assistant") {
		t.Error("'assistant' should be valid")
	}
	if IsValidRole("invalid") {
		t.Error("'invalid' should not be valid")
	}
}

func TestCountTokens(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Hello world")}}},
	}

	tokens := CountTokens(timeline)
	// Rough estimate: base (4) + role (2) + text (~11/4=2) = ~8
	if tokens < 4 {
		t.Errorf("Expected at least 4 tokens, got %d", tokens)
	}
}

func TestFormatTimelineForDebugging(t *testing.T) {
	timeline := createTestTimeline()
	formatted := FormatTimelineForDebugging(timeline)

	if formatted == "" || formatted == "[empty timeline]" {
		t.Error("FormatTimelineForDebugging returned empty")
	}

	// Should contain item count
	if formatted[:10] != "Timeline (" {
		t.Errorf("Unexpected format start: %s", formatted[:min(20, len(formatted))])
	}
}

func TestTruncateString(t *testing.T) {
	if truncateString("hello", 10) != "hello" {
		t.Error("truncateString should not change short strings")
	}

	truncated := truncateString("hello world", 8)
	if len(truncated) != 8 {
		t.Errorf("Expected length 8, got %d", len(truncated))
	}
	if truncated[len(truncated)-3:] != "..." {
		t.Error("truncateString should add ellipsis")
	}
}

func TestValidateTTL(t *testing.T) {
	if err := ValidateTTL(3600); err != nil {
		t.Errorf("Valid TTL failed: %v", err)
	}
	if err := ValidateTTL(-1); !errors.Is(err, ErrInvalidTTL) {
		t.Errorf("Expected ErrInvalidTTL for negative: %v", err)
	}
	if err := ValidateTTL(30); !errors.Is(err, ErrInvalidTTL) {
		t.Errorf("Expected ErrInvalidTTL for too small: %v", err)
	}
}

func TestIsWaitingForFunctionOutputs(t *testing.T) {
	// Has pending function calls
	timeline := Timeline{
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
	}
	if !IsWaitingForFunctionOutputs(timeline) {
		t.Error("Should be waiting for function outputs")
	}

	// All function calls have outputs
	timeline = Timeline{
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
		{Type: "function_call_output", FunctionCallOutput: &types.InputFunctionCallOutput{CallID: "fc_1"}},
	}
	if IsWaitingForFunctionOutputs(timeline) {
		t.Error("Should not be waiting - all calls have outputs")
	}
}

func TestEnsureAssistantResponse(t *testing.T) {
	// Ends with assistant message
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}},
	}
	if !EnsureAssistantResponse(timeline) {
		t.Error("Should be assistant response")
	}

	// Ends with user message
	timeline = Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}
	if EnsureAssistantResponse(timeline) {
		t.Error("Should not be assistant response")
	}

	// Ends with function call
	timeline = Timeline{
		{Type: "function_call"},
	}
	if !EnsureAssistantResponse(timeline) {
		t.Error("Function call should count as assistant response")
	}
}

func TestTransformForNextTurn(t *testing.T) {
	responseTimeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant, Content: types.MessageContent{Text: strPtr("Response")}}},
	}
	newInput := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("New input")}}},
	}

	result := TransformForNextTurn(responseTimeline, newInput)
	if len(result) != 2 {
		t.Errorf("Expected 2 items, got %d", len(result))
	}
}

func TestLastMessageRole(t *testing.T) {
	timeline := Timeline{
		{Type: "function_call"},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleAssistant}},
	}

	if LastMessageRole(timeline) != types.RoleAssistant {
		t.Error("LastMessageRole failed")
	}

	// No messages
	timeline = Timeline{{Type: "function_call"}}
	if LastMessageRole(timeline) != "" {
		t.Error("Expected empty role for no messages")
	}
}

func TestGetFunctionCallOutputs(t *testing.T) {
	timeline := Timeline{
		{Type: "function_call"},
		{Type: "function_call_output"},
		{Type: "message"},
		{Type: "function_call_output"},
	}

	outputs := GetFunctionCallOutputs(timeline)
	if len(outputs) != 2 {
		t.Errorf("Expected 2 outputs, got %d", len(outputs))
	}
}

func TestEmptyTimeline(t *testing.T) {
	empty := EmptyTimeline()
	if len(empty) != 0 {
		t.Error("EmptyTimeline should return empty slice")
	}
}

func TestTimelineIsEmpty(t *testing.T) {
	if !TimelineIsEmpty(nil) {
		t.Error("nil timeline should be empty")
	}
	if !TimelineIsEmpty(Timeline{}) {
		t.Error("empty timeline should be empty")
	}
	if TimelineIsEmpty(Timeline{{Type: "message"}}) {
		t.Error("non-empty timeline should not be empty")
	}
}

func TestTimelineSize(t *testing.T) {
	if TimelineSize(nil) != 0 {
		t.Error("nil timeline size should be 0")
	}
	if TimelineSize(Timeline{{}, {}, {}}) != 3 {
		t.Error("timeline size should be 3")
	}
}

func TestCompactTimeline(t *testing.T) {
	timeline := Timeline{
		{Type: "message"},
		{Type: "reasoning"},
		{Type: "function_call"},
		{Type: "reasoning"},
	}

	// With reasoning
	compact := CompactTimeline(timeline, true)
	if len(compact) != 4 {
		t.Errorf("Expected 4 items with reasoning, got %d", len(compact))
	}

	// Without reasoning
	compact = CompactTimeline(timeline, false)
	if len(compact) != 2 {
		t.Errorf("Expected 2 items without reasoning, got %d", len(compact))
	}
}

func TestStripFunctionCallOutputs(t *testing.T) {
	timeline := Timeline{
		{Type: "message"},
		{Type: "function_call_output"},
		{Type: "message"},
	}

	stripped := StripFunctionCallOutputs(timeline)
	if len(stripped) != 2 {
		t.Errorf("Expected 2 items, got %d", len(stripped))
	}
	for _, item := range stripped {
		if item.Type == "function_call_output" {
			t.Error("function_call_output should be stripped")
		}
	}
}

func TestTruncateTimelineFromStart(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("First")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Second")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser, Content: types.MessageContent{Text: strPtr("Third")}}},
	}

	truncated := TruncateTimelineFromStart(timeline, 2)
	if len(truncated) != 2 {
		t.Errorf("Expected 2 items, got %d", len(truncated))
	}
	if *truncated[0].Message.Content.Text != "First" {
		t.Error("Should keep items from start")
	}
}

func TestAsFunctionCallInput(t *testing.T) {
	timeline := Timeline{
		{Type: "function_call", FunctionCall: &types.InputFunctionCall{CallID: "fc_1"}},
		{Type: "message"},
	}

	asInput := AsFunctionCallInput(timeline)
	if asInput[0].Type != "function_call_output" {
		t.Error("function_call should be converted to function_call_output")
	}
}

func TestGetSystemMessage(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleSystem, Content: types.MessageContent{Text: strPtr("System")}}},
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}

	sys := GetSystemMessage(timeline)
	if sys == nil || *sys.Message.Content.Text != "System" {
		t.Error("GetSystemMessage failed")
	}

	// No system message
	timeline = Timeline{{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}}}
	sys = GetSystemMessage(timeline)
	if sys != nil {
		t.Error("Expected nil for no system message")
	}
}

func TestHasSystemMessage(t *testing.T) {
	timeline := Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleSystem}},
	}
	if !HasSystemMessage(timeline) {
		t.Error("HasSystemMessage should return true")
	}

	timeline = Timeline{
		{Type: "message", Message: &types.InputMessage{Role: types.RoleUser}},
	}
	if HasSystemMessage(timeline) {
		t.Error("HasSystemMessage should return false")
	}
}

func TestSanitizeAndValidateTimeline(t *testing.T) {
	valid := createTestTimeline()
	result, err := SanitizeAndValidateTimeline(valid)
	if err != nil {
		t.Errorf("Valid timeline failed: %v", err)
	}
	if len(result) != len(valid) {
		t.Error("Sanitize changed timeline length")
	}

	invalid := Timeline{{Type: "message", Message: nil}}
	_, err = SanitizeAndValidateTimeline(invalid)
	if err == nil {
		t.Error("Expected error for invalid timeline")
	}
}

func TestSanitizeTimelineForStorage(t *testing.T) {
	timeline := createTestTimeline()
	sanitized := SanitizeTimelineForStorage(timeline)
	if len(sanitized) != len(timeline) {
		t.Error("SanitizeTimelineForStorage changed timeline length")
	}
}

func TestIsValidResponseID(t *testing.T) {
	if !IsValidResponseID("resp_valid_id") {
		t.Error("'resp_valid_id' should be valid")
	}
	if IsValidResponseID("invalid") {
		t.Error("'invalid' should not be valid")
	}
	if IsValidResponseID("") {
		t.Error("empty string should not be valid")
	}
}

func TestExtractResponseIDFromPreviousResponseID(t *testing.T) {
	// Valid ID with prefix
	result := ExtractResponseIDFromPreviousResponseID("resp_123")
	if result != "resp_123" {
		t.Errorf("Expected 'resp_123', got %s", result)
	}

	// ID without prefix - should return as-is
	result = ExtractResponseIDFromPreviousResponseID("123")
	if result != "123" {
		t.Errorf("Expected '123', got %s", result)
	}
}

func TestConfigFromMap(t *testing.T) {
	m := map[string]interface{}{
		"backend":       "memory",
		"max_entries":   100,
		"ttl":           "1h",
		"key_prefix":    "test:",
		"use_cluster":   false,
	}

	config, err := StoreConfigFromMap(m)
	if err != nil {
		t.Fatalf("StoreConfigFromMap failed: %v", err)
	}

	if config.Backend != "memory" {
		t.Errorf("Expected backend 'memory', got %s", config.Backend)
	}
	if config.MaxEntries != 100 {
		t.Errorf("Expected max_entries 100, got %d", config.MaxEntries)
	}
}

func TestBackendDescription(t *testing.T) {
	desc := BackendDescription(BackendMemory)
	if desc == "" || desc == "Unknown backend" {
		t.Error("BackendDescription should return valid description for Memory")
	}

	desc = BackendDescription(BackendRedis)
	if desc == "" || desc == "Unknown backend" {
		t.Error("BackendDescription should return valid description for Redis")
	}

	desc = BackendDescription("invalid")
	if desc != "Unknown backend" {
		t.Error("BackendDescription should return 'Unknown backend' for invalid")
	}
}

func TestMultiStore(t *testing.T) {
	ctx := context.Background()
	primary := NewMemoryStore()
	secondary := NewMemoryStore()

	multi := NewMultiStore(primary, secondary)

	items := createTestTimeline()
	if err := multi.Put(ctx, "resp_multi", items); err != nil {
		t.Fatalf("MultiStore Put failed: %v", err)
	}

	// Should read from primary
	got, err := multi.Get(ctx, "resp_multi")
	if err != nil {
		t.Fatalf("MultiStore Get failed: %v", err)
	}
	if len(got) != len(items) {
		t.Errorf("Expected %d items, got %d", len(items), len(got))
	}

	// Should exist in both
	if exists, _ := primary.Exists(ctx, "resp_multi"); !exists {
		t.Error("Should exist in primary")
	}
	if exists, _ := secondary.Exists(ctx, "resp_multi"); !exists {
		t.Error("Should exist in secondary")
	}

	// Delete
	if err := multi.Delete(ctx, "resp_multi"); err != nil {
		t.Fatalf("MultiStore Delete failed: %v", err)
	}

	if exists, _ := primary.Exists(ctx, "resp_multi"); exists {
		t.Error("Should not exist in primary after delete")
	}
}

func TestApplyDefaults(t *testing.T) {
	config := StoreConfig{}
	config.ApplyDefaults()

	if config.Backend != DefaultBackend {
		t.Errorf("Expected default backend %s, got %s", DefaultBackend, config.Backend)
	}
	if config.KeyPrefix != DefaultKeyPrefix {
		t.Errorf("Expected default key prefix %s, got %s", DefaultKeyPrefix, config.KeyPrefix)
	}
	if config.MaxEntries != DefaultMaxEntries {
		t.Errorf("Expected default max entries %d, got %d", DefaultMaxEntries, config.MaxEntries)
	}
}

func TestGetStoreInfo(t *testing.T) {
	store := NewMemoryStore()
	info := GetStoreInfo(store)

	if info.Backend != BackendMemory {
		t.Errorf("Expected backend %s, got %s", BackendMemory, info.Backend)
	}
	if !info.Connected {
		t.Error("Expected store to be connected")
	}
}

func TestConfigHelp(t *testing.T) {
	help := ConfigHelp()
	if help == "" {
		t.Error("ConfigHelp should return non-empty string")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
