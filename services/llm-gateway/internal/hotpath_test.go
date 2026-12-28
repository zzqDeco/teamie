package gateway_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"teamie/services/llm-gateway/internal/app"
	"teamie/services/llm-gateway/internal/domain"
)

type failingRecordStore struct {
	*memoryStore
	recordErr error
}

func (f *failingRecordStore) Record(context.Context, domain.Usage) error {
	return f.recordErr
}

type simpleSuccessModel struct{}

func (simpleSuccessModel) Chat(context.Context, domain.ResolvedModel, string, string, ...int) (string, int64, int64, error) {
	return `{"ok":true}`, 10, 5, nil
}

func (simpleSuccessModel) Stream(_ context.Context, _ domain.ResolvedModel, _, _ string, emit func(string) error, _ ...int) (int64, int64, error) {
	if err := emit(`{"delta":"hi"}`); err != nil {
		return 0, 0, err
	}
	return 10, 5, nil
}

func TestActiveWatcherDoesNotInvalidatePingCacheWhenConfigUnchanged(t *testing.T) {
	crypto := testCipher(t)
	encKey, err := crypto.Encrypt("fixture-secret-key")
	if err != nil {
		t.Fatal(err)
	}
	base := &memoryStore{
		c: Config{
			Providers: []ProviderProfile{
				{ID: "pa", DisplayName: "Provider A", BaseURL: "https://1.1.1.1/v1", CipherKey: encKey, Enabled: true},
			},
			Models: []ModelProfile{
				{ID: "m1", ProviderID: "pa", Model: "model-1", Enabled: true},
			},
			Routing: ModelRoutingConfig{DefaultModelID: "m1"},
		},
	}
	store := &cachedPingStore{memoryStore: base}
	modelProv := &blockingModels{started: make(chan modelCallProbe, 2)}
	svc := app.New(
		store,
		crypto,
		modelProv,
		nil,
		testToken,
		app.WithActiveReconcileInterval(20*time.Millisecond),
	)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		svc.StreamChat(ctx, "owner-1", "agent-1", "session-1", "run-1", "", "{}", nil, func(StreamEvent) error { return nil })
	}()

	var probe modelCallProbe
	select {
	case probe = <-modelProv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not start")
	}

	// Let several 20ms active-watcher ticks run while config is unchanged.
	time.Sleep(120 * time.Millisecond)
	if got := store.invalidations.Load(); got != 0 {
		t.Fatalf("expected 0 Ping cache invalidations while config unchanged, got %d", got)
	}

	// Mutate persisted store directly (simulating a sibling slot write) -> watcher invalidates once and cancels call.
	base.mu.Lock()
	base.c.Models[0].Enabled = false
	base.mu.Unlock()

	select {
	case <-probe.ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("active watcher did not cancel stream after model disablement")
	}
	if got := store.invalidations.Load(); got < 1 {
		t.Fatalf("expected Ping cache invalidation when config changed, got %d", got)
	}

	cancel()
	wg.Wait()
}

func TestStoreRecordFailureDoesNotDiscardCompletedInferenceOrStream(t *testing.T) {
	crypto := testCipher(t)
	encKey, err := crypto.Encrypt("fixture-secret-key")
	if err != nil {
		t.Fatal(err)
	}
	store := &failingRecordStore{
		memoryStore: &memoryStore{
			c: Config{
				Providers: []ProviderProfile{
					{ID: "pa", DisplayName: "Provider A", BaseURL: "https://1.1.1.1/v1", CipherKey: encKey, Enabled: true},
				},
				Models: []ModelProfile{
					{ID: "m1", ProviderID: "pa", Model: "model-1", Enabled: true},
				},
				Routing: ModelRoutingConfig{DefaultModelID: "m1"},
			},
		},
		recordErr: errors.New("db write timeout"),
	}
	svc := app.New(store, crypto, simpleSuccessModel{}, nil, testToken)

	// 1. Unary CallChat still returns OK response and exposes UsageRecordError separately.
	callOut := svc.CallChat(context.Background(), "owner-1", "agent-1", "session-1", "run-1", "{}")
	if !callOut.Result.OK || callOut.Result.ResponseJSON != `{"ok":true}` || callOut.Failure != nil {
		t.Fatalf("CallChat discarded completed response on Store.Record error: %+v", callOut)
	}
	if callOut.UsageRecordError == nil {
		t.Fatal("expected UsageRecordError to be populated for observability warning")
	}

	// 2. Streaming StreamChat still emits terminal "done" instead of "error" 503 usage_unavailable.
	var events []StreamEvent
	streamOut := svc.StreamChat(context.Background(), "owner-1", "agent-1", "session-1", "run-2", "", "{}", nil, func(ev StreamEvent) error {
		events = append(events, ev)
		return nil
	})
	if streamOut.Failure != nil || streamOut.Phase != "terminal-write" {
		t.Fatalf("StreamChat failed on Store.Record error: %+v", streamOut)
	}
	if streamOut.UsageRecordError == nil {
		t.Fatal("expected StreamOutcome.UsageRecordError to be populated")
	}
	if len(events) != 2 || events[0].Type != "chunk" || events[1].Type != "done" {
		t.Fatalf("expected [chunk, done] stream events, got %+v", events)
	}
}
