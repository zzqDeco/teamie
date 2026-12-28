package worker_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"teamie/services/agent-runtime/internal/adapter/worker"
	"teamie/services/agent-runtime/internal/app"
	"teamie/services/agent-runtime/internal/domain"
)

type stubControl struct {
	mu       sync.Mutex
	profiles []domain.AgentProfile
}

func (c *stubControl) GetAgentProfile(context.Context, string) (*domain.AgentProfile, error) {
	return nil, nil
}

func (c *stubControl) ListAgentProfiles(context.Context) ([]domain.AgentProfile, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]domain.AgentProfile, len(c.profiles))
	copy(out, c.profiles)
	return out, nil
}

func (c *stubControl) ReportRuntimeState(context.Context, string, string, string, bool) error {
	return nil
}

func (c *stubControl) Ping(context.Context) error { return nil }

type stubSessionRepo struct {
	domain.SessionRepository
	acquired atomic.Int32
	released atomic.Int32
}

func (r *stubSessionRepo) AcquireLease(_ context.Context, agentID, owner string) (*domain.Lease, error) {
	r.acquired.Add(1)
	return &domain.Lease{AgentID: agentID, Owner: owner, Fence: 1}, nil
}

func (r *stubSessionRepo) ReleaseLease(_ context.Context, _ *domain.Lease) {
	r.released.Add(1)
}

type stubEngine struct {
	domain.RuntimeEngine
	working      atomic.Int32
	canceledTask atomic.Int32
	cancelResult atomic.Bool
	cancelHook   func(agentID string) bool
}

func (e *stubEngine) OwnerID() string { return "worker-owner-1" }

func (e *stubEngine) CancelAgentTasks(_ context.Context, agentID string) bool {
	e.canceledTask.Add(1)
	if e.cancelHook != nil {
		return e.cancelHook(agentID)
	}
	return e.cancelResult.Load()
}

func (e *stubEngine) WorkAgent(ctx context.Context, _ domain.AgentProfile, _ *domain.Lease) {
	e.working.Add(1)
	<-ctx.Done()
}

func TestWorkerCoordinatorAcquiresAndReleasesLease(t *testing.T) {
	ctrl := &stubControl{
		profiles: []domain.AgentProfile{
			{ID: "11111111-1111-1111-1111-111111111111", Enabled: true, Revision: 1},
			{ID: "22222222-2222-2222-2222-222222222222", Enabled: false, Revision: 1},
		},
	}
	sessions := &stubSessionRepo{}
	eng := &stubEngine{}
	eng.cancelResult.Store(true)
	svc := &app.Service{
		Control:  ctrl,
		Sessions: sessions,
		Engine:   eng,
	}
	w := worker.New(svc)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if eng.working.Load() == 1 && eng.canceledTask.Load() >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if eng.working.Load() != 1 {
		t.Fatalf("expected 1 active worker, got %d", eng.working.Load())
	}
	if eng.canceledTask.Load() < 1 {
		t.Fatalf("expected disabled agent tasks to be canceled")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker coordinator did not shut down cleanly")
	}
	if sessions.released.Load() != 1 {
		t.Fatalf("expected lease release on shutdown, got %d", sessions.released.Load())
	}
}

func TestWorkerDeduplicatesConfirmedDisabledCancellationAndRetriesFailures(t *testing.T) {
	const disabledID = "22222222-2222-2222-2222-222222222222"
	ctrl := &stubControl{
		profiles: []domain.AgentProfile{
			{ID: disabledID, Enabled: false, Revision: 1},
		},
	}
	sessions := &stubSessionRepo{}
	var attempts atomic.Int32
	eng := &stubEngine{
		cancelHook: func(string) bool {
			// First attempt fails to confirm physical stop; second attempt succeeds.
			return attempts.Add(1) >= 2
		},
	}
	svc := &app.Service{
		Control:  ctrl,
		Sessions: sessions,
		Engine:   eng,
	}
	w := &worker.Worker{App: svc, PollInterval: 15 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()

	// Wait for retry to succeed and observe multiple subsequent ticks without extra calls.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && attempts.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(90 * time.Millisecond)
	if got := attempts.Load(); got != 2 {
		t.Fatalf("expected 1 failed + 1 confirmed cancel then steady-state dedup, got %d calls", got)
	}

	// Bumping revision triggers a fresh confirmation pass and then deduplicates again.
	ctrl.mu.Lock()
	ctrl.profiles = []domain.AgentProfile{{ID: disabledID, Enabled: false, Revision: 2}}
	ctrl.mu.Unlock()

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && attempts.Load() < 3 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(90 * time.Millisecond)
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected exactly 1 cancel call after revision bump, got %d total", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker coordinator did not shut down cleanly")
	}
}
