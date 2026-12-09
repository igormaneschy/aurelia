package cron

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNormalizeMCPServers(t *testing.T) {
	t.Parallel()

	got, err := normalizeMCPServers([]string{" vault ", "notebooklm", "vault"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"notebooklm", "vault"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalize = %v, want %v", got, want)
	}

	wildcard, err := normalizeMCPServers([]string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wildcard, []string{"*"}) {
		t.Fatalf("wildcard = %v", wildcard)
	}

	for name, servers := range map[string][]string{
		"wildcard mixed": {"*", "vault"},
		"empty name":     {""},
		"comma":          {"a,b"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := normalizeMCPServers(servers); err == nil {
				t.Fatalf("normalize(%v) succeeded, want error", servers)
			}
		})
	}
}

func TestMCPServersJSONRoundTrip(t *testing.T) {
	t.Parallel()

	encoded := encodeMCPServers([]string{"vault", "notebooklm"})
	if encoded != `["notebooklm","vault"]` {
		t.Fatalf("encoded = %s", encoded)
	}
	decoded, err := decodeMCPServers(encoded)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"notebooklm", "vault"}
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("decoded = %v, want %v", decoded, want)
	}

	if _, err := decodeMCPServers("not-json"); err == nil {
		t.Fatal("decode of invalid JSON succeeded")
	}
}

func TestApprovalFingerprintTreatsNilAndEmptyMCPServersTheSame(t *testing.T) {
	t.Parallel()

	nilJob := CronJob{ID: "job", OwnerUserID: "1", Prompt: "p"}
	emptyJob := nilJob
	emptyJob.MCPServers = []string{}
	first, err := approvalFingerprint(nilJob)
	if err != nil {
		t.Fatal(err)
	}
	second, err := approvalFingerprint(emptyJob)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("nil and empty MCP grants produced different fingerprints")
	}
}

func TestCorruptMCPServersValueDoesNotStallDueQueue(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)
	svc := NewService(store, nil)
	jobID, err := svc.CreateJob(ctx, CronJob{
		OwnerUserID: "1", TargetChatID: 42, ScheduleType: "cron",
		CronExpr: "* * * * *", Prompt: "report", MCPServers: []string{"notebooklm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("get job: %v", err)
	}
	definitionHash, err := approvalFingerprint(*job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, jobID, job.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE cron_jobs SET mcp_servers = 'not-json' WHERE id = ?`, jobID); err != nil {
		t.Fatal(err)
	}
	// The definition trigger drops the prior approval when the grant changes.
	// Record a fresh approval for the corrupted definition so the due query
	// selects the bad row and the tolerant scan is actually exercised.
	reloaded, err := store.GetJob(ctx, jobID)
	if err != nil || reloaded == nil {
		t.Fatalf("reloaded job: %v", err)
	}
	newHash, err := approvalFingerprint(*reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if newHash == definitionHash {
		t.Fatal("corrupt grant did not change the definition fingerprint")
	}
	if err := store.saveApproval(ctx, jobID, reloaded.OwnerUserID, newHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}

	jobs, err := store.ListDueJobs(ctx, time.Now().UTC().Add(2*time.Hour), 10)
	if err != nil {
		t.Fatalf("ListDueJobs failed on a corrupt row: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("due jobs = %d, want 1", len(jobs))
	}
	if jobs[0].MCPServers != nil {
		t.Fatalf("corrupt grant decoded to %v, want nil", jobs[0].MCPServers)
	}
}
