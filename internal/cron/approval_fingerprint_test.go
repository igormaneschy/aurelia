package cron

import (
	"testing"
	"time"
)

func TestApprovalFingerprintBindsJobDefinition(t *testing.T) {
	when := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	original := CronJob{
		ID: "job-1", OwnerUserID: "123", TargetChatID: 456, TargetThreadID: 7,
		AgentName: "reporter", Cwd: "/workspace", ScheduleType: "once",
		RunAt: &when, Prompt: "prepare report", Timezone: "UTC",
	}
	baseline, err := approvalFingerprint(original)
	if err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*CronJob){
		"id":              func(j *CronJob) { j.ID = "job-2" },
		"owner":           func(j *CronJob) { j.OwnerUserID = "999" },
		"chat":            func(j *CronJob) { j.TargetChatID++ },
		"thread":          func(j *CronJob) { j.TargetThreadID++ },
		"agent":           func(j *CronJob) { j.AgentName = "other" },
		"cwd":             func(j *CronJob) { j.Cwd = "/other" },
		"schedule type":   func(j *CronJob) { j.ScheduleType = "cron" },
		"cron expression": func(j *CronJob) { j.CronExpr = "0 9 * * *" },
		"timestamp":       func(j *CronJob) { changed := when.Add(time.Hour); j.RunAt = &changed },
		"prompt":          func(j *CronJob) { j.Prompt = "different report" },
		"timezone":        func(j *CronJob) { j.Timezone = "America/Sao_Paulo" },
		"mcp servers":     func(j *CronJob) { j.MCPServers = []string{"notebooklm"} },
		"memory admin":    func(j *CronJob) { j.AllowMemoryAdmin = true },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			changed := original
			mutate(&changed)
			got, err := approvalFingerprint(changed)
			if err != nil {
				t.Fatal(err)
			}
			if got == baseline {
				t.Fatalf("changed %s did not invalidate approval fingerprint", name)
			}
		})
	}
}

func TestApprovalFingerprintIgnoresExecutionBookkeeping(t *testing.T) {
	job := CronJob{ID: "job-1", OwnerUserID: "123", Prompt: "report"}
	before, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	job.LastRunAt, job.NextRunAt = &now, &now
	job.LastStatus, job.LastError = "failed", "temporary error"
	job.UpdatedAt, job.CreatedAt = now, now
	job.Active = true
	after, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("execution bookkeeping changed approval fingerprint")
	}
}
