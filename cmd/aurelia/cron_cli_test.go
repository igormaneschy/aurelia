package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func TestRunCronCLI_BootstrapsInstanceDirectory(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"list"}); err != nil {
		t.Fatalf("cron list with fresh AURELIA_HOME: %v", err)
	}
}

func TestRunCronCLI_AddRequiresAnOwner(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"add", "0 9 * * *", "report"}); err == nil {
		t.Fatal("created a cron job without an owner, so it could never be reviewed")
	}
}

func TestRunCronCLI_OwnerRequiredForMutations(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"add", "0 9 * * *", "report", "--chat-id", "7", "--owner-user-id", "owner-x"}); err != nil {
		t.Fatalf("cron add: %v", err)
	}
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	jobID := singleJobIDForOwner(t, resolver, "owner-x")

	// No --owner-user-id and no configured default owner: every mutation fails
	// with the actionable message and leaves the job alone.
	for _, cmd := range []string{"del", "pause", "resume"} {
		err := runCronCLI([]string{cmd, jobID})
		if err == nil {
			t.Fatalf("cron %s without an owner succeeded", cmd)
		}
		if !strings.Contains(err.Error(), "--owner-user-id is required") {
			t.Fatalf("cron %s error = %v, want actionable owner message", cmd, err)
		}
	}
	assertJobActive(t, resolver, jobID, true)

	// An explicit owner that does not own the job cannot mutate it.
	for _, cmd := range []string{"del", "pause", "resume"} {
		if err := runCronCLI([]string{cmd, jobID, "--owner-user-id", "owner-y"}); err == nil {
			t.Fatalf("cron %s with another owner succeeded", cmd)
		}
	}
	assertJobActive(t, resolver, jobID, true)
}

func singleJobIDForOwner(t *testing.T, resolver *runtime.PathResolver, ownerUserID string) string {
	t.Helper()

	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	jobs, err := store.ListJobsByOwner(context.Background(), ownerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs for owner %s = %d, want 1", ownerUserID, len(jobs))
	}
	return jobs[0].ID
}

func assertJobActive(t *testing.T, resolver *runtime.PathResolver, jobID string, wantActive bool) {
	t.Helper()

	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	job, err := store.GetJob(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	if job == nil {
		t.Fatalf("job %s is missing", jobID)
	}
	if job.Active != wantActive {
		t.Fatalf("job %s active = %t, want %t", jobID, job.Active, wantActive)
	}
}

func TestRunCronCLI_CannotApproveJobs(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"add", "0 9 * * *", "report", "--chat-id", "7", "--owner-user-id", "42"}); err != nil {
		t.Fatalf("cron add: %v", err)
	}
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := store.ListJobsByOwner(context.Background(), "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].ApprovalRecorded {
		t.Fatal("new CLI job started approved")
	}
	jobID := jobs[0].ID
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	if err := runCronCLI([]string{"approve", jobID}); err != nil {
		t.Fatalf("unknown CLI command: %v", err)
	}

	reopened, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	stored, err := reopened.GetJob(context.Background(), jobID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.ApprovalRecorded {
		t.Fatal("CLI command approved a job")
	}
}

func TestRunCronCLI_ThreadIDIsPlacementOnly(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	// The service rejects past one-shots (ErrOneShotRunAtInPast), so the job
	// is created in the future; placement itself confers no approval.
	future := time.Now().UTC().Add(time.Hour)
	if err := runCronCLI([]string{"once", future.Format(time.RFC3339), "report", "--chat-id", "-700", "--thread-id", "12", "--owner-user-id", "42"}); err != nil {
		t.Fatalf("cron once: %v", err)
	}
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	jobs, err := store.ListJobsByOwner(context.Background(), "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	job := jobs[0]
	if job.TargetChatID != -700 || job.TargetThreadID != 12 {
		t.Fatalf("unexpected CLI placement: %d/%d", job.TargetChatID, job.TargetThreadID)
	}
	if job.ApprovalRecorded {
		t.Fatal("CLI job started approved")
	}
	checkCLIApprovalGate(t, store, job)
	checkCLIPrivateFallback(t, store)
}

func checkCLIApprovalGate(t *testing.T, store *cron.SQLiteCronStore, job cron.CronJob) {
	t.Helper()
	// Backdate next_run_at through the store so the job is due by time:
	// staying out of ListDueJobs then proves the approval gate, not the
	// schedule.
	past := time.Now().UTC().Add(-time.Hour)
	job.NextRunAt = &past
	if err := store.UpdateJob(context.Background(), job); err != nil {
		t.Fatalf("backdate next_run_at: %v", err)
	}
	due, err := store.ListDueJobs(context.Background(), time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range due {
		if j.ID == job.ID {
			t.Fatal("unapproved CLI job entered the due queue")
		}
	}
	cards, err := store.ListDueActivationCards(context.Background(), time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].JobID != job.ID {
		t.Fatalf("due cards = %v, want exactly one for %s", cards, job.ID)
	}
}

func checkCLIPrivateFallback(t *testing.T, store *cron.SQLiteCronStore) {
	t.Helper()
	probe := &cliCardProbe{store: store}
	dispatch := cron.NewActivationCardDispatcher(cron.CardPorts{
		Store: store, Sender: probe, Reviews: probe, Policy: probe, Clock: probe,
	})
	if err := dispatch.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(probe.sent) != 1 {
		t.Fatalf("sent %d cards, want exactly one", len(probe.sent))
	}
	msg := probe.sent[0]
	if !msg.Fallback || msg.ChatID != 42 || msg.ThreadID != 0 {
		t.Fatal("forged group placement must fall back to the owner's private chat")
	}
	if msg.Review == nil {
		t.Fatal("missing card review")
	}
	if reviewed := msg.Review.Job; reviewed.TargetChatID != 42 || reviewed.TargetThreadID != 0 || reviewed.ApprovalRecorded {
		t.Fatal("the stored job must be pending and moved before review")
	}
}

type cliCardProbe struct {
	store *cron.SQLiteCronStore
	sent  []cron.CardMessage
}

func (*cliCardProbe) Now() time.Time             { return time.Now() }
func (*cliCardProbe) OwnerAllowed(id int64) bool { return id == 42 }
func (*cliCardProbe) GroupAllowed(int64) bool    { return false }

func (p *cliCardProbe) ReviewDigest(ctx context.Context, id, owner string) (*cron.ApprovalReview, error) {
	job, err := p.store.GetJobByOwnerAndID(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, errors.New("owner has no matching job")
	}
	return &cron.ApprovalReview{Job: *job}, nil
}

func (p *cliCardProbe) SendCard(_ context.Context, msg cron.CardMessage) error {
	p.sent = append(p.sent, msg)
	return nil
}

func TestRunCronCLI_RejectsInvalidThreadID(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	for _, value := range []string{"0", "-3", "abc", "1.5"} {
		err := runCronCLI([]string{"add", "0 9 * * *", "report", "--chat-id", "7", "--owner-user-id", "42", "--thread-id", value})
		if err == nil {
			t.Fatalf("--thread-id %q was accepted", value)
		}
	}
	// A missing value is rejected too, and no job was created along the way.
	if err := runCronCLI([]string{"add", "0 9 * * *", "report", "--owner-user-id", "42", "--thread-id"}); err == nil {
		t.Fatal("--thread-id without a value was accepted")
	}
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	jobs, err := store.ListJobsByOwner(context.Background(), "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Fatalf("invalid --thread-id created %d jobs", len(jobs))
	}
}

func TestParseThreadIDFlag(t *testing.T) {
	t.Parallel()

	v, err := parseThreadIDFlag([]string{"--chat-id", "7", "--thread-id", "12"})
	if err != nil || v != 12 {
		t.Fatalf("parseThreadIDFlag = (%d, %v), want (12, nil)", v, err)
	}
	v, err = parseThreadIDFlag([]string{"--chat-id", "7"})
	if err != nil || v != 0 {
		t.Fatalf("parseThreadIDFlag without the flag = (%d, %v), want (0, nil)", v, err)
	}
	for _, args := range [][]string{
		{"--thread-id"},
		{"--thread-id", "abc"},
		{"--thread-id", "0"},
		{"--thread-id", "-1"},
		{"--thread-id", "2.5"},
	} {
		if _, err := parseThreadIDFlag(args); err == nil {
			t.Fatalf("parseThreadIDFlag(%v) succeeded", args)
		}
	}
}
func TestParseCapabilityGrantFlags(t *testing.T) {
	t.Parallel()

	grant, err := parseCapabilityGrantFlags([]string{
		"--cwd", "/workspace",
		"--mcp-server", "notebooklm",
		"--mcp-servers", "vault,other",
		"--allow-memory-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantServers := []string{"notebooklm", "vault", "other"}
	if !reflect.DeepEqual(grant.MCPServers, wantServers) {
		t.Fatalf("servers = %v, want %v", grant.MCPServers, wantServers)
	}
	if !grant.AllowMemoryAdmin {
		t.Fatal("memory admin flag was not parsed")
	}

	if _, err := parseCapabilityGrantFlags([]string{"--mcp-server"}); err == nil {
		t.Fatal("--mcp-server without a value succeeded")
	}
	if _, err := parseCapabilityGrantFlags([]string{"--mcp-servers"}); err == nil {
		t.Fatal("--mcp-servers without a value succeeded")
	}
}
