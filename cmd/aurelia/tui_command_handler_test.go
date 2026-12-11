package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/commandresult"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/ipc"
)

func TestTUIStructuredCommandFallback(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	if err := handler(ctx, ipc.IPCMessage{
		Type: "command",
		Text: "/help",
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}
	events := emitter.snapshot()
	if len(events) < 2 || events[1].Type != ipc.EventTypeMessage {
		t.Fatalf("events = %#v, want message fallback", events)
	}
}

func TestTUIStructuredCommands(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	if err := handler(ctx, ipc.IPCMessage{
		Type:         "command",
		Text:         "/help",
		Capabilities: []string{"structured_commands"},
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}
	events := emitter.snapshot()
	if len(events) < 2 || events[1].Type != ipc.EventTypeCommandResult {
		t.Fatalf("events = %#v, want command_result", events)
	}
	var result commandresult.Result
	if err := json.Unmarshal([]byte(events[1].Body), &result); err != nil {
		t.Fatalf("decode command result: %v", err)
	}
	if result.Kind != "help" || result.Text == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestTUIUsageStructured(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	emitter := &lockedEmit{}
	handler := makeTUIHandler(a)
	if err := handler(ctx, ipc.IPCMessage{
		Type:         "command",
		Text:         "/usage",
		Capabilities: []string{"structured_commands"},
	}, emitter.emit); err != nil {
		t.Fatalf("handler: %v", err)
	}
	events := emitter.snapshot()
	if len(events) < 2 || events[1].Type != ipc.EventTypeCommandResult {
		t.Fatalf("events = %#v, want command_result", events)
	}
	var result commandresult.Result
	if err := json.Unmarshal([]byte(events[1].Body), &result); err != nil {
		t.Fatalf("decode command result: %v", err)
	}
	if result.Kind != "usage" {
		t.Fatalf("kind = %q, want usage", result.Kind)
	}
}

func TestTUICronListOwnerScoped(t *testing.T) {
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatalf("NewSQLiteCronStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	owner := "50929027"
	other := "111111"
	for _, job := range []cron.CronJob{
		{ID: "job-a", OwnerUserID: owner, TargetChatID: -9000001, AgentName: "general", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "owner job", Active: true},
		{ID: "job-b", OwnerUserID: other, TargetChatID: -9000001, AgentName: "general", ScheduleType: "cron", CronExpr: "0 10 * * *", Prompt: "other job", Active: true},
	} {
		if err := store.CreateJob(ctx, job); err != nil {
			t.Fatalf("CreateJob %s: %v", job.ID, err)
		}
	}

	a, _, cleanup := testApp(t)
	defer cleanup()
	a.cronStore = store

	text, kind, data := handleTUICron(ctx, a, 50929027, "/cron list")
	if kind != "cron_list" {
		t.Fatalf("kind = %q, want cron_list", kind)
	}
	if !strings.Contains(text, "job-a") || strings.Contains(text, "job-b") {
		t.Fatalf("cron list leaked another owner's job: %s", text)
	}
	payload, ok := data.(commandresult.CronList)
	if !ok || len(payload.Jobs) != 1 || payload.Jobs[0].ID != "job-a" {
		t.Fatalf("payload = %#v", data)
	}
	// The seeded job was never reviewed on Telegram, so the payload must carry
	// approval_recorded=false alongside the job (the desktop renders it as pending).
	job, err := store.GetJobByOwnerAndID(ctx, owner, "job-a")
	if err != nil || job == nil {
		t.Fatalf("GetJobByOwnerAndID: %v", err)
	}
	if payload.Jobs[0].ApprovalRecorded != job.ApprovalRecorded {
		t.Fatalf("approval_recorded = %v, want %v", payload.Jobs[0].ApprovalRecorded, job.ApprovalRecorded)
	}
	if payload.Jobs[0].ApprovalRecorded {
		t.Fatalf("freshly seeded job must not be recorded as approved")
	}
	encoded, err := json.Marshal(payload.Jobs[0])
	if err != nil {
		t.Fatalf("marshal job: %v", err)
	}
	if !strings.Contains(string(encoded), `"id":"job-a"`) {
		t.Fatalf("json payload lost the job id: %s", encoded)
	}
}
