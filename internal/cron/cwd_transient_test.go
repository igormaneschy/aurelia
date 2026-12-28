package cron

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/security"
)

// fakeCwdChecker scripts the outcome of validating an effective cwd and counts
// attempts, so tests can prove one dispatch makes exactly one attempt.
type fakeCwdChecker struct {
	err   error
	calls int
}

func (f *fakeCwdChecker) check(raw string) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return validateCronCwd(raw)
}

// transientCwdErr simulates a stale mount: a real *fs.PathError carrying EIO.
// The errno is synthetic because a real transient mount cannot be produced here.
func transientCwdErr(path string) error {
	return &fs.PathError{Op: "stat", Path: path, Err: syscall.EIO}
}

func missingCwdErr(path string) error {
	return &fs.PathError{Op: "stat", Path: path, Err: syscall.ENOENT}
}

// approvedCwdFixture stores a job owned by user 123, optionally with an agent
// supplying its cwd, and grants its current definition and effective request.
type approvedCwdFixture struct {
	store    *SQLiteCronStore
	executor *fakeBridgeExecutor
	runtime  *BridgeCronRuntime
	checker  *fakeCwdChecker
	job      CronJob
	policy   string
}

func newApprovedCwdFixture(t *testing.T, job CronJob, agent *agents.Agent) *approvedCwdFixture {
	t.Helper()
	registry := &fakeRegistry{agents: map[string]*agents.Agent{}}
	if agent != nil {
		registry.agents[agent.Name] = agent
	}
	f := &approvedCwdFixture{
		store:    newTestCronStore(t),
		executor: &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}},
		checker:  &fakeCwdChecker{},
	}
	f.runtime = NewBridgeCronRuntime(nil, registry, &fakePersona{prompt: "base"}, "", "")
	f.runtime.execute = f.executor.Execute
	f.runtime.checkCwd = f.checker.check
	f.runtime.SetApprovalStore(f.store)

	job.OwnerUserID = "123"
	job.TargetChatID = 123
	job.Active = true
	if err := f.store.CreateJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	f.job = f.reload(t, job.ID)
	f.approve(t)
	return f
}

func (f *approvedCwdFixture) reload(t *testing.T, id string) CronJob {
	t.Helper()
	stored, err := f.store.GetJob(context.Background(), id)
	if err != nil || stored == nil {
		t.Fatalf("reload job %q: %v", id, err)
	}
	return *stored
}

// approve grants the current definition and effective request, as a human
// review would, then reloads the job at its new review revision.
func (f *approvedCwdFixture) approve(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	request, err := f.runtime.prepareJobRequest(ctx, f.job)
	if err != nil {
		t.Fatalf("prepareJobRequest() error = %v", err)
	}
	f.policy, err = approvalRequestFingerprint(request)
	if err != nil {
		t.Fatalf("approvalRequestFingerprint() error = %v", err)
	}
	definition, err := approvalFingerprint(f.job)
	if err != nil {
		t.Fatalf("approvalFingerprint() error = %v", err)
	}
	if err := f.store.saveApproval(ctx, f.job.ID, f.job.OwnerUserID, definition, f.policy); err != nil {
		t.Fatal(err)
	}
	f.job = f.reload(t, f.job.ID)
}

func (f *approvedCwdFixture) grantRows(t *testing.T) int {
	t.Helper()
	var count int
	if err := f.store.db.QueryRow(`SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?`, f.job.ID).Scan(&count); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	return count
}

func (f *approvedCwdFixture) executionRows(t *testing.T) []CronExecution {
	t.Helper()
	executions, err := f.store.ListExecutionsByJob(context.Background(), f.job.ID)
	if err != nil {
		t.Fatalf("ListExecutionsByJob() error = %v", err)
	}
	return executions
}

func newTestScheduler(t *testing.T, f *approvedCwdFixture, now time.Time) *Scheduler {
	t.Helper()
	scheduler, err := NewScheduler(f.store, f.runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute, Concurrency: 1})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}
	return scheduler
}

func TestApprovedCwdErrorClassification(t *testing.T) {
	t.Parallel()
	onMount := func(errno error) error { return &fs.PathError{Op: "stat", Path: "/mnt/share", Err: errno} }
	tests := []struct {
		name          string
		err           error
		wantTransient bool
	}{
		{"EIO is transient", onMount(syscall.EIO), true},
		{"ETIMEDOUT is transient", onMount(syscall.ETIMEDOUT), true},
		{"ESTALE is transient", onMount(syscall.ESTALE), true},
		{"EHOSTDOWN is transient", onMount(syscall.EHOSTDOWN), true},
		{"ENOTCONN is transient", onMount(syscall.ENOTCONN), true},
		{"EMFILE is transient", onMount(syscall.EMFILE), true},
		{"ENFILE is transient", onMount(syscall.ENFILE), true},
		{"EINTR is transient", onMount(syscall.EINTR), true},
		{"EAGAIN is transient", onMount(syscall.EAGAIN), true},
		{"ENOMEM is transient", onMount(syscall.ENOMEM), true},
		{"wrapped EMFILE is transient", fmt.Errorf("resolve: %w", onMount(syscall.EMFILE)), true},
		{"ENOENT is definitive", onMount(syscall.ENOENT), false},
		{"ENOTDIR is definitive", onMount(syscall.ENOTDIR), false},
		{"EACCES is definitive", onMount(syscall.EACCES), false},
		{"EPERM is definitive", onMount(syscall.EPERM), false},
		{"EROFS is definitive", onMount(syscall.EROFS), false},
		{"unclassified error is definitive", errors.New("cwd check failed"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyApprovedCwdError(tt.err)
			if transient := errors.Is(got, ErrCwdUnavailable); transient != tt.wantTransient {
				t.Fatalf("transient = %v, want %v (outcome %v)", transient, tt.wantTransient, got)
			}
			if !tt.wantTransient && !errors.Is(got, errApprovedCwdDefinitive) {
				t.Fatalf("definitive outcome not marked: %v", got)
			}
			if strings.Contains(got.Error(), "/mnt/share") {
				t.Fatalf("outcome leaks the local path: %q", got)
			}
		})
	}
}

func TestRealCwdFailuresAreDefinitive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		cwd     string
		wantErr error
	}{
		{"missing path is ENOENT", filepath.Join(dir, "missing"), syscall.ENOENT},
		{"path below a file is ENOTDIR", filepath.Join(regular, "child"), syscall.ENOTDIR},
		{"regular file is not a directory", regular, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validateCronCwd(tt.cwd)
			if err == nil {
				t.Fatal("validateCronCwd() accepted an unusable cwd")
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("validateCronCwd() error = %v, want errno %v", err, tt.wantErr)
			}
			got := classifyApprovedCwdError(err)
			if errors.Is(got, ErrCwdUnavailable) || !errors.Is(got, errApprovedCwdDefinitive) {
				t.Fatalf("real failure classified as %v, want definitive", got)
			}
		})
	}
}

func TestTransientApprovedCwdKeepsGrantAndDispatchesNothing(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-transient-cwd", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0

	_, err := f.runtime.ExecuteJob(ctx, f.job)
	if !errors.Is(err, ErrCwdUnavailable) {
		t.Fatalf("transient cwd: got %v, want ErrCwdUnavailable", err)
	}
	assertTransientOutcome(t, f, due)

	current := f.reload(t, f.job.ID)
	approved, err := f.store.matchesApproval(ctx, current, f.policy)
	if err != nil || !approved {
		t.Fatalf("grant no longer matches after transient failure: approved=%v err=%v", approved, err)
	}
}

func TestTransientAgentCwdKeepsGrant(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	agent := &agents.Agent{Name: "reports", Cwd: t.TempDir(), CapabilityProfile: "execute_safe"}
	f := newApprovedCwdFixture(t, CronJob{ID: "job-agent-cwd", AgentName: "reports", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", NextRunAt: &due}, agent)
	f.checker.err = transientCwdErr(agent.Cwd)
	f.checker.calls = 0

	_, err := f.runtime.ExecuteJob(ctx, f.job)
	if !errors.Is(err, ErrCwdUnavailable) {
		t.Fatalf("transient agent cwd: got %v, want ErrCwdUnavailable", err)
	}
	assertTransientOutcome(t, f, due)
}

// assertTransientOutcome checks what a transient dispatch must leave untouched:
// one cwd attempt, no bridge request, the grant, the occurrence and no execution row.
func assertTransientOutcome(t *testing.T, f *approvedCwdFixture, wantNext time.Time) {
	t.Helper()
	if f.checker.calls != 1 {
		t.Fatalf("cwd attempts = %d, want exactly 1 per dispatch", f.checker.calls)
	}
	if f.executor.lastReq.Command != "" {
		t.Fatal("transient cwd reached the bridge")
	}
	if f.grantRows(t) != 1 {
		t.Fatal("transient cwd revoked the grant")
	}
	current := f.reload(t, f.job.ID)
	if current.NextRunAt == nil || !current.NextRunAt.Equal(wantNext) || current.LastRunAt != nil || !current.Active {
		t.Fatalf("transient cwd consumed the occurrence: next=%v last=%v active=%v", current.NextRunAt, current.LastRunAt, current.Active)
	}
	if len(f.executionRows(t)) != 0 {
		t.Fatal("transient cwd left an execution row")
	}
	if claims := f.claimRows(t); claims != 0 {
		t.Fatalf("transient cwd recorded %d dispatch claims, want 0", claims)
	}
}

func (f *approvedCwdFixture) claimRows(t *testing.T) int {
	t.Helper()
	var count int
	if err := f.store.db.QueryRow(`SELECT COUNT(*) FROM cron_job_dispatch_claims WHERE job_id = ?`, f.job.ID).Scan(&count); err != nil {
		t.Fatalf("count dispatch claims: %v", err)
	}
	return count
}

func TestDefinitiveApprovedCwdFailureRevokesGrant(t *testing.T) {
	f := newApprovedCwdFixture(t, CronJob{ID: "job-missing-cwd", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir()}, nil)
	f.checker.err = missingCwdErr(f.job.Cwd)

	_, err := f.runtime.ExecuteJob(context.Background(), f.job)
	if !errors.Is(err, ErrApprovalRequired) || errors.Is(err, ErrCwdUnavailable) {
		t.Fatalf("definitive cwd: got %v, want approval required only", err)
	}
	if f.executor.lastReq.Command != "" {
		t.Fatal("definitive cwd reached the bridge")
	}
	if f.grantRows(t) != 0 {
		t.Fatal("definitive cwd failure kept the grant")
	}
}

// The dispatch snapshot is taken before a newer approval; the two steps run
// sequentially, which models the interleaving without goroutines.
func TestStaleDispatchAfterNewerApprovalKeepsGrantSequential(t *testing.T) {
	f := newApprovedCwdFixture(t, CronJob{ID: "job-concurrent-review", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir()}, nil)
	stale := f.job
	f.approve(t) // a newer review of the same job, read after the dispatch snapshot
	if f.job.reviewRevision == stale.reviewRevision {
		t.Fatal("a new grant did not advance the review revision; stale check would be unsafe")
	}
	f.checker.err = missingCwdErr(stale.Cwd)

	_, err := f.runtime.ExecuteJob(context.Background(), stale)
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("stale dispatch: got %v, want approval required", err)
	}
	if f.grantRows(t) != 1 {
		t.Fatal("stale revocation deleted a newer concurrent grant")
	}
}

func TestJobWithoutCwdIsNotDeferredByCwdChecks(t *testing.T) {
	ctx := context.Background()
	agent := &agents.Agent{Name: "reader", CapabilityProfile: "read_only"}
	f := newApprovedCwdFixture(t, CronJob{ID: "job-no-cwd", AgentName: "reader", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report"}, agent)
	f.checker.err = transientCwdErr("unused")
	f.checker.calls = 0

	if _, err := f.runtime.ExecuteJob(ctx, f.job); err != nil {
		t.Fatalf("job without cwd: ExecuteJob() error = %v", err)
	}
	if f.checker.calls != 0 || f.executor.lastReq.Command != "query" {
		t.Fatalf("job without cwd: cwd checks = %d, bridge command = %q", f.checker.calls, f.executor.lastReq.Command)
	}
}

func TestPolicyChangeRevokesGrantWithHealthyCwd(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, CronJob{ID: "job-policy-change", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir()}, nil)
	cfg := security.DefaultConfig()
	if cfg.Mode == "block" {
		cfg.Mode = "warn"
	} else {
		cfg.Mode = "block"
	}
	f.runtime.SetSecurityConfig(&cfg)

	_, err := f.runtime.ExecuteJob(ctx, f.job)
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("changed policy: got %v, want approval required", err)
	}
	if f.executor.lastReq.Command != "" {
		t.Fatal("changed policy reached the bridge")
	}
	if f.grantRows(t) != 0 {
		t.Fatal("policy change kept the outdated grant")
	}
}

func TestSchedulerDefersRecurringOccurrenceOnTransientCwdAndRunsOnceAfterRecovery(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	due := now.Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-recurring-cwd", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	scheduler := newTestScheduler(t, f, now)

	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	assertTransientOutcome(t, f, due)

	f.checker.err = nil
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() after recovery error = %v", err)
	}
	assertSingleSuccessAfterRecovery(t, f)

	f.executor.lastReq = bridge.Request{}
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() second tick error = %v", err)
	}
	if f.executor.lastReq.Command != "" || len(f.executionRows(t)) != 1 {
		t.Fatal("recovered occurrence ran again on the next tick")
	}
}

// assertSingleSuccessAfterRecovery checks the recovered tick ran exactly once.
func assertSingleSuccessAfterRecovery(t *testing.T, f *approvedCwdFixture) {
	t.Helper()
	executions := f.executionRows(t)
	if f.executor.lastReq.Command != "query" || len(executions) != 1 || executions[0].Status != ExecutionStatusSuccess {
		t.Fatalf("recovered tick: command=%q executions=%+v", f.executor.lastReq.Command, executions)
	}
	if claims := f.claimRows(t); claims != 1 {
		t.Fatalf("recovered tick recorded %d dispatch claims, want exactly 1", claims)
	}
}

func TestSchedulerKeepsTransientOneOffPending(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	runAt := now.Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-oneoff-cwd", ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Cwd: t.TempDir()}, nil)
	scheduler := newTestScheduler(t, f, now)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0

	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	assertTransientOutcome(t, f, runAt)
}
