package cron

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

// fairnessEnv is a real SQLite queue of approved jobs. Blocked cwds fail with a
// transient error; every other job is healthy. It counts cwd attempts per tick.
type fairnessEnv struct {
	t          *testing.T
	store      *SQLiteCronStore
	runtime    *BridgeCronRuntime
	executor   *fakeBridgeExecutor
	sched      *Scheduler
	now        time.Time
	mu         sync.Mutex
	blocked    map[string]bool
	seenTick   map[string]bool
	checks     int
	duplicates int
}

func newFairnessEnv(t *testing.T) *fairnessEnv {
	t.Helper()
	env := &fairnessEnv{t: t, store: newTestCronStore(t), now: time.Now().UTC().Round(0),
		blocked: map[string]bool{}, seenTick: map[string]bool{}}
	env.executor = &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{"reader": {Name: "reader", CapabilityProfile: "read_only"}}}
	env.runtime = NewBridgeCronRuntime(nil, registry, &fakePersona{prompt: "base"}, "", "")
	env.runtime.execute = env.executor.Execute
	env.runtime.checkCwd = env.checkCwd
	env.runtime.SetApprovalStore(env.store)
	sched, err := NewScheduler(env.store, env.runtime, staticClock{now: env.now}, SchedulerConfig{PollInterval: time.Minute, Concurrency: 1})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}
	env.sched = sched
	return env
}

func (e *fairnessEnv) checkCwd(raw string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.checks++
	if e.seenTick[raw] {
		e.duplicates++
	}
	e.seenTick[raw] = true
	if e.blocked[raw] {
		return "", transientCwdErr(raw)
	}
	return validateCronCwd(raw)
}

func (e *fairnessEnv) unblockAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.blocked = map[string]bool{}
}

func (e *fairnessEnv) queueBase() time.Time { return e.now.Add(-2 * time.Hour) }

func deferredID(i int) string { return fmt.Sprintf("deferred-%03d", i) }

func (e *fairnessEnv) seedJob(id, cwd, agent string, nextRun time.Time) {
	e.t.Helper()
	ctx := context.Background()
	job := CronJob{ID: id, OwnerUserID: "123", TargetChatID: 123, Cwd: cwd, AgentName: agent,
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Active: true, NextRunAt: &nextRun}
	if err := e.store.CreateJob(ctx, job); err != nil {
		e.t.Fatalf("CreateJob(%s) error = %v", id, err)
	}
	stored, err := e.store.GetJob(ctx, id)
	if err != nil || stored == nil {
		e.t.Fatalf("GetJob(%s) error = %v", id, err)
	}
	request, err := e.runtime.prepareJobRequest(ctx, *stored)
	if err != nil {
		e.t.Fatalf("prepareJobRequest(%s) error = %v", id, err)
	}
	policy, err := approvalRequestFingerprint(request)
	if err != nil {
		e.t.Fatalf("approvalRequestFingerprint(%s) error = %v", id, err)
	}
	definition, err := approvalFingerprint(*stored)
	if err != nil {
		e.t.Fatalf("approvalFingerprint(%s) error = %v", id, err)
	}
	if err := e.store.saveApproval(ctx, id, "123", definition, policy); err != nil {
		e.t.Fatalf("saveApproval(%s) error = %v", id, err)
	}
}

// seedQueue stores n approved jobs with blocked cwds, oldest first, and an
// optional healthy job (no cwd) that becomes due after all of them.
func (e *fairnessEnv) seedQueue(n int, healthy bool) {
	e.t.Helper()
	cwds := make([]string, 0, n)
	for i := 0; i < n; i++ {
		cwd := e.t.TempDir()
		e.seedJob(deferredID(i), cwd, "", e.queueBase().Add(time.Duration(i)*time.Second))
		cwds = append(cwds, cwd)
	}
	if healthy {
		e.seedJob("healthy", "", "reader", e.now.Add(-time.Hour))
	}
	e.mu.Lock()
	for _, cwd := range cwds {
		e.blocked[cwd] = true
	}
	e.mu.Unlock()
}

// tick runs one scheduler tick and returns how many cwd checks it made.
func (e *fairnessEnv) tick() int {
	e.t.Helper()
	e.mu.Lock()
	e.seenTick = map[string]bool{}
	before := e.checks
	e.mu.Unlock()
	if _, err := e.sched.RunDueJobs(context.Background()); err != nil {
		e.t.Fatalf("RunDueJobs() error = %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checks - before
}

func (e *fairnessEnv) executed(id string) int {
	e.t.Helper()
	execs, err := e.store.ListExecutionsByJob(context.Background(), id)
	if err != nil {
		e.t.Fatalf("ListExecutionsByJob(%s) error = %v", id, err)
	}
	return len(execs)
}

func (e *fairnessEnv) count(query, id string) int {
	e.t.Helper()
	var n int
	if err := e.store.db.QueryRow(query, id).Scan(&n); err != nil {
		e.t.Fatalf("count query error = %v", err)
	}
	return n
}

// assertDeferredPending checks the first n seeded jobs keep their grant and their
// unchanged occurrence, with no execution and no dispatch claim.
func (e *fairnessEnv) assertDeferredPending(n int) {
	e.t.Helper()
	for i := 0; i < n; i++ {
		id := deferredID(i)
		job, err := e.store.GetJob(context.Background(), id)
		if err != nil || job == nil {
			e.t.Fatalf("GetJob(%s) error = %v", id, err)
		}
		wantNext := e.queueBase().Add(time.Duration(i) * time.Second)
		if !job.Active || job.NextRunAt == nil || !job.NextRunAt.Equal(wantNext) || job.LastRunAt != nil {
			e.t.Fatalf("%s occurrence changed: active=%v next=%v last=%v", id, job.Active, job.NextRunAt, job.LastRunAt)
		}
		if e.count(`SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?`, id) != 1 {
			e.t.Fatalf("%s lost its grant", id)
		}
		if e.executed(id) != 0 || e.count(`SELECT COUNT(*) FROM cron_job_dispatch_claims WHERE job_id = ?`, id) != 0 {
			e.t.Fatalf("%s ran or was claimed while its cwd was unavailable", id)
		}
	}
}

func (e *fairnessEnv) assertNoDuplicateChecks() {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.duplicates != 0 {
		e.t.Fatalf("%d cwd checks repeated within one tick", e.duplicates)
	}
}

func TestHealthyJobBehindFiftyDeferredRunsOnSecondTick(t *testing.T) {
	env := newFairnessEnv(t)
	env.seedQueue(50, true)

	if got := env.tick(); got != 50 {
		t.Fatalf("tick 1 cwd checks = %d, want the 50-job page", got)
	}
	if env.executed("healthy") != 0 {
		t.Fatal("healthy job ran before its page")
	}
	if got := env.tick(); got != 0 {
		t.Fatalf("tick 2 cwd checks = %d, want 0 (page holds only the healthy job)", got)
	}
	if env.executed("healthy") != 1 {
		t.Fatalf("healthy executions = %d, want 1 on tick 2", env.executed("healthy"))
	}
	env.assertDeferredPending(50)
	env.assertNoDuplicateChecks()
}

func TestHealthyJobBehindOneHundredTwentyDeferredRunsOnThirdTick(t *testing.T) {
	env := newFairnessEnv(t)
	env.seedQueue(120, true)

	got := []int{env.tick(), env.tick(), env.tick()}
	if got[0] != 50 || got[1] != 50 || got[2] != 20 {
		t.Fatalf("cwd checks per tick = %v, want [50 50 20]", got)
	}
	if env.executed("healthy") != 1 {
		t.Fatalf("healthy executions = %d, want 1 by tick 3", env.executed("healthy"))
	}
	env.assertDeferredPending(120)
	env.assertNoDuplicateChecks()
}

func TestDeferredQueueWrapsAndRetriesEachOccurrenceOncePerTick(t *testing.T) {
	env := newFairnessEnv(t)
	env.seedQueue(120, false)

	got := []int{env.tick(), env.tick(), env.tick(), env.tick()}
	if got[0] != 50 || got[1] != 50 || got[2] != 20 || got[3] != 50 {
		t.Fatalf("cwd checks per tick = %v, want [50 50 20 50] (wrap after the short page)", got)
	}
	env.assertNoDuplicateChecks()
	env.assertDeferredPending(120)
}

func allDeferredExecuted(env *fairnessEnv, n int) bool {
	for i := 0; i < n; i++ {
		if env.executed(deferredID(i)) == 0 {
			return false
		}
	}
	return true
}

func TestRecoveredDeferredQueueRunsEachOccurrenceOnce(t *testing.T) {
	env := newFairnessEnv(t)
	env.seedQueue(120, true)
	for i := 0; i < 3; i++ {
		env.tick()
	}
	env.unblockAll()
	for i := 0; i < 6 && !allDeferredExecuted(env, 120); i++ {
		env.tick()
	}
	env.tick() // one more tick must not run anything again

	for i := 0; i < 120; i++ {
		if n := env.executed(deferredID(i)); n != 1 {
			t.Fatalf("%s executed %d times after recovery, want 1", deferredID(i), n)
		}
	}
	if n := env.executed("healthy"); n != 1 {
		t.Fatalf("healthy executed %d times, want 1", n)
	}
}

func TestConcurrentTicksShareQueueCursorWithoutRace(t *testing.T) {
	env := newFairnessEnv(t)
	env.seedQueue(120, false)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.sched.RunDueJobs(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent RunDueJobs() error = %v", err)
		}
	}
	env.assertDeferredPending(120)
}
