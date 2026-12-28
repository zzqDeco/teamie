package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"teamie/contracts/gen/agent/kitex_gen/agent"
	"teamie/services/sandbox/internal/domain"
)

func TestSetMaxConcurrentAndRecoverExceedingConfiguredSlots(t *testing.T) {
	engine := newManagedFixture()
	root := t.TempDir()
	workspaceRoot := filepath.Join(root, "workspaces")
	stateRoot := filepath.Join(root, "state")

	s, err := New(engine, token, image, workspaceRoot, stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	s.SetMaxConcurrent(2)

	req1 := &agent.SandboxStartRequest{ServiceToken: token, AgentId: "agent-a", RunId: "run-1", TaskId: "task-1", Command: "sleep 10"}
	req2 := &agent.SandboxStartRequest{ServiceToken: token, AgentId: "agent-b", RunId: "run-2", TaskId: "task-2", Command: "sleep 10"}
	req3 := &agent.SandboxStartRequest{ServiceToken: token, AgentId: "agent-c", RunId: "run-3", TaskId: "task-3", Command: "sleep 10"}

	r1, _ := s.Start(context.Background(), req1)
	r2, _ := s.Start(context.Background(), req2)
	if !r1.Ok || !r2.Ok {
		t.Fatalf("expected 2 concurrent tasks to start with MaxConcurrent=2, got r1=%+v r2=%+v", r1, r2)
	}
	r3, _ := s.Start(context.Background(), req3)
	if r3.Ok || r3.GetErrorCode() != "sandbox_busy" {
		t.Fatalf("expected 3rd task to hit sandbox_busy, got %+v", r3)
	}

	waitRunning := func(svc *Service, agentID, taskID string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := svc.Get(context.Background(), &agent.SandboxTaskRequest{ServiceToken: token, AgentId: agentID, TaskId: taskID})
			if got.Ok && got.State == "running" {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("task %s/%s did not reach running state", agentID, taskID)
	}
	waitRunning(s, "agent-a", "task-1")
	waitRunning(s, "agent-b", "task-2")

	// Detach supervisor while both durable containers continue running.
	s.Close()

	// Restart with a LOWER slot limit (1) than the 2 active durable containers.
	reopened, err := New(engine, token, image, workspaceRoot, stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.SetMaxConcurrent(1)

	if err := reopened.Recover(context.Background()); err != nil {
		t.Fatalf("Recover must adopt durable tasks even when active count exceeds slot cap, got: %v", err)
	}

	// Complete both containers and verify both reach terminal completed cleanly without deadlock.
	engine.finish("teamie-task-"+taskKey("agent-a", "task-1")[:32], 0)
	engine.finish("teamie-task-"+taskKey("agent-b", "task-2")[:32], 0)

	waitCompleted := func(svc *Service, agentID, taskID string) {
		t.Helper()
		key := taskKey(agentID, taskID)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			got, _ := svc.Get(context.Background(), &agent.SandboxTaskRequest{ServiceToken: token, AgentId: agentID, TaskId: taskID})
			svc.TaskMu.Lock()
			tReceipt := svc.Tasks[key]
			cleaned := tReceipt != nil && tReceipt.CleanupDone
			svc.TaskMu.Unlock()
			if got.Ok && got.State == "completed" && cleaned {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("task %s/%s did not finish and clean up after recovery", agentID, taskID)
	}
	waitCompleted(reopened, "agent-a", "task-1")
	waitCompleted(reopened, "agent-b", "task-2")

	// Slot is now free again once the recovered observer goroutines finish releasing s.slots.
	var r4 *agent.SandboxTaskResponse
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r4, _ = reopened.Start(context.Background(), req3)
		if r4.Ok {
			break
		}
		if r4.GetErrorCode() != "sandbox_busy" {
			t.Fatalf("unexpected error starting task-3 after recovery: %+v", r4)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !r4.Ok {
		t.Fatalf("expected slot to be reusable after recovered tasks completed, got %+v", r4)
	}
	waitRunning(reopened, "agent-c", "task-3")
	engine.finish("teamie-task-"+taskKey("agent-c", "task-3")[:32], 0)
	waitCompleted(reopened, "agent-c", "task-3")
}

func TestReceiptTTLPruningPreventsPermanentCapacityLockout(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	engine := &fakeEngine{}
	s := fixture(t, engine)
	s.OutputNow = func() time.Time { return now }
	// supervisor.lock + 2 receipts = 3 entries hits cap=3.
	s.MaxStateEntries = 3

	// 1. Create 1 completed unary Exec receipt + 1 legacy file receipt (no UpdatedAt, using ModTime).
	execRes, _ := s.Exec(context.Background(), &agent.SandboxExecRequest{
		ServiceToken: token, AgentId: "agent-a", RunId: "run-1", RequestId: "req-old-exec", Command: "echo hi", TimeoutSeconds: 10,
	})
	if !execRes.Ok {
		t.Fatalf("initial exec failed: %+v", execRes)
	}
	legacyFilePath := filepath.Join(s.StateRoot, digest("agent-a\x00file\x00req-legacy-file")+".file.json")
	if err := writeAtomicJSON(legacyFilePath, fileReceipt{
		Version: 1, Fingerprint: "fp-legacy", State: "complete", Operation: "write", Path: "a.txt", ExpectedHash: "h", DataJSON: `{}`,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(legacyFilePath, now, now); err != nil {
		t.Fatal(err)
	}

	// Before 7 days elapse, unexpired receipts must NOT be pruned -> sandbox_capacity.
	now = now.Add(domain.ReceiptRetention - time.Minute)
	blockedExec, _ := s.Exec(context.Background(), &agent.SandboxExecRequest{
		ServiceToken: token, AgentId: "agent-a", RunId: "run-2", RequestId: "req-blocked", Command: "echo 2", TimeoutSeconds: 10,
	})
	if blockedExec.Ok || blockedExec.GetErrorCode() != "sandbox_capacity" {
		t.Fatalf("expected sandbox_capacity while receipts are unexpired, got %+v", blockedExec)
	}

	// After 7 days elapse, Exec prunes expired completed receipts and succeeds.
	now = now.Add(2 * time.Minute)
	unblockedExec, _ := s.Exec(context.Background(), &agent.SandboxExecRequest{
		ServiceToken: token, AgentId: "agent-a", RunId: "run-2", RequestId: "req-after-ttl", Command: "echo 2", TimeoutSeconds: 10,
	})
	if !unblockedExec.Ok {
		t.Fatalf("expected Exec to succeed after pruning expired receipts, got %+v", unblockedExec)
	}
	if _, err := os.Stat(legacyFilePath); !os.IsNotExist(err) {
		t.Fatalf("expected expired legacy file receipt to be pruned, stat err=%v", err)
	}

	// 2. Active/non-terminal receipts must NEVER be pruned even after >7d.
	runningPath := s.receiptPath("agent-a", "req-still-running")
	if err := writeReceipt(runningPath, Receipt{Fingerprint: "fp-run", State: "running", UpdatedAt: now.Add(-14 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// Currently entries = supervisor.lock + req-after-ttl (fresh) + req-still-running (running) = 3.
	// Advance 8 days: req-after-ttl expires (pruned -> 2 entries), req-still-running MUST survive.
	now = now.Add(8 * 24 * time.Hour)
	content := []byte("hello-binary")
	sum := sha256.Sum256(content)
	impRes, _ := s.ImportFile(context.Background(), &agent.SandboxImportRequest{
		ServiceToken: token,
		AgentId:      "agent-a",
		RunId:        "run-3",
		RequestId:    "req-import-1",
		Path:         "/workspace/bin.dat",
		Content:      content,
		Sha256:       hex.EncodeToString(sum[:]),
	})
	if !impRes.Ok {
		t.Fatalf("expected ImportFile to prune expired exec receipt and succeed, got %+v", impRes)
	}
	if _, err := os.Stat(runningPath); err != nil {
		t.Fatalf("non-terminal running receipt must never be pruned, stat err=%v", err)
	}
}

func TestReceiptTTLPruningPreservesActiveAndRenewsV2TaskReceipts(t *testing.T) {
	engine := newStampedFixture()
	s := fixture(t, engine)
	setTime := retentionClock(s)
	base := s.outputTime()
	// supervisor.lock + 2 files = 3 entries hits cap=3.
	s.MaxStateEntries = 3
	// Use a 12h receipt TTL (< 24h OutputRetention) to test that unexpired retained output
	// protects a terminal v2 task receipt even after receipt age exceeds ReceiptRetention.
	s.ReceiptRetention = 12 * time.Hour

	// Seed a terminal v2 task receipt with cleaned-up container and output spool.
	seed := seedOutputReceipt(t, s, "task-old-v2", "completed", true, "hello output")
	key := taskKey("agent-a", "task-old-v2")
	s.TaskMu.Lock()
	if err := s.retainOutputLocked(key, seed, false); err != nil {
		s.TaskMu.Unlock()
		t.Fatal(err)
	}
	s.TaskMu.Unlock()
	// Entries: supervisor.lock, key.task.json, key.output = 3.

	// At base + 13h: receipt age > 12h, but OutputExpiresAt (base + 24h) is still in the future -> MUST NOT prune.
	setTime(base.Add(13 * time.Hour))
	reqNew := &agent.SandboxStartRequest{ServiceToken: token, AgentId: "agent-a", RunId: "run-new", TaskId: "task-new", Command: "echo ok"}
	blocked, _ := s.Start(context.Background(), reqNew)
	if blocked.Ok || blocked.GetErrorCode() != "sandbox_capacity" {
		t.Fatalf("expected task with unexpired retained output to block pruning, got %+v", blocked)
	}

	// At base + 25h: both OutputRetention (24h) and ReceiptRetention (12h) have elapsed -> both .output and .task.json are pruned and Start succeeds.
	setTime(base.Add(25 * time.Hour))
	started, _ := s.Start(context.Background(), reqNew)
	if !started.Ok {
		t.Fatalf("expected Start to prune expired v2 task receipt and spool, got %+v", started)
	}
	if _, err := os.Stat(s.taskPath(key)); !os.IsNotExist(err) {
		t.Fatalf("expected expired task receipt to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(s.outputPath(key)); !os.IsNotExist(err) {
		t.Fatalf("expected expired task output spool to be removed, stat err=%v", err)
	}
}
