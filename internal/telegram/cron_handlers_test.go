package telegram

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/cron"
)

type fakeCronCommandService struct {
	addRecurringCalls []struct {
		userID   string
		chatID   int64
		threadID int
		expr     string
		prompt   string
		cwd      string
		tzName   string
		grant    cron.CapabilityGrant
	}
	addOnceCalls []struct {
		userID    string
		chatID    int64
		threadID  int
		timestamp string
		prompt    string
		cwd       string
		grant     cron.CapabilityGrant
	}
	listByOwnerCalls  []string
	pauseByOwnerCalls []struct {
		userID string
		jobID  string
	}
	resumeByOwnerCalls []struct {
		userID string
		jobID  string
	}
	deleteByOwnerCalls []struct {
		userID string
		jobID  string
	}
	deleteCalls []string // tracked for unscoped DeleteJob

	jobs    []cron.CronJob
	addErr  error
	listErr error
}

func (f *fakeCronCommandService) AddRecurringJob(ctx context.Context, userID string, chatID int64, threadID int, expr, prompt, cwd, tzName string, grant cron.CapabilityGrant) (string, error) {
	f.addRecurringCalls = append(f.addRecurringCalls, struct {
		userID   string
		chatID   int64
		threadID int
		expr     string
		prompt   string
		cwd      string
		tzName   string
		grant    cron.CapabilityGrant
	}{userID: userID, chatID: chatID, threadID: threadID, expr: expr, prompt: prompt, cwd: cwd, tzName: tzName, grant: grant})
	if f.addErr != nil {
		return "", f.addErr
	}
	return "job-recurring-1", nil
}

func (f *fakeCronCommandService) AddOnceJob(ctx context.Context, userID string, chatID int64, threadID int, timestamp, prompt, cwd string, grant cron.CapabilityGrant) (string, error) {
	f.addOnceCalls = append(f.addOnceCalls, struct {
		userID    string
		chatID    int64
		threadID  int
		timestamp string
		prompt    string
		cwd       string
		grant     cron.CapabilityGrant
	}{userID: userID, chatID: chatID, threadID: threadID, timestamp: timestamp, prompt: prompt, cwd: cwd, grant: grant})
	if f.addErr != nil {
		return "", f.addErr
	}
	return "job-once-1", nil
}

func (f *fakeCronCommandService) ListJobs(ctx context.Context, chatID int64) ([]cron.CronJob, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.jobs, nil
}

func (f *fakeCronCommandService) ListJobsByOwner(ctx context.Context, ownerUserID string) ([]cron.CronJob, error) {
	f.listByOwnerCalls = append(f.listByOwnerCalls, ownerUserID)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.jobs, nil
}

func (f *fakeCronCommandService) PauseJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	f.pauseByOwnerCalls = append(f.pauseByOwnerCalls, struct {
		userID string
		jobID  string
	}{userID: ownerUserID, jobID: jobID})
	for i := range f.jobs {
		if f.jobs[i].ID == jobID && f.jobs[i].OwnerUserID == ownerUserID {
			f.jobs[i].Active = false
		}
	}
	return nil
}

func (f *fakeCronCommandService) ResumeJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	f.resumeByOwnerCalls = append(f.resumeByOwnerCalls, struct {
		userID string
		jobID  string
	}{userID: ownerUserID, jobID: jobID})
	for i := range f.jobs {
		if f.jobs[i].ID == jobID && f.jobs[i].OwnerUserID == ownerUserID {
			f.jobs[i].Active = true
		}
	}
	return nil
}

func (f *fakeCronCommandService) DeleteJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	f.deleteByOwnerCalls = append(f.deleteByOwnerCalls, struct {
		userID string
		jobID  string
	}{userID: ownerUserID, jobID: jobID})
	for i := range f.jobs {
		if f.jobs[i].ID == jobID && f.jobs[i].OwnerUserID == ownerUserID {
			f.jobs = append(f.jobs[:i], f.jobs[i+1:]...)
			break
		}
	}
	return nil
}

func TestCronCommandHandler_HandleText_AddRecurring(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)

	reply, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron add "0 8 * * 1-5" "Me mande o resumo da manha"`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if len(service.addRecurringCalls) != 1 {
		t.Fatalf("expected one recurring add call, got %d", len(service.addRecurringCalls))
	}
	call := service.addRecurringCalls[0]
	if call.expr != "0 8 * * 1-5" || call.prompt != "Me mande o resumo da manha" {
		t.Fatalf("unexpected recurring add args: %#v", call)
	}
	if !strings.Contains(reply, "job-recurring-1") {
		t.Fatalf("expected reply to include created job id, got %q", reply)
	}
}

func TestCronCommandHandler_HandleText_AddRecurringWithCwd(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)

	_, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron add "0 8 * * *" "Run report" --cwd "/Volumes/Dados/Workspaces/AutoTradersOMQS"`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if len(service.addRecurringCalls) != 1 {
		t.Fatalf("expected one recurring add call, got %d", len(service.addRecurringCalls))
	}
	if got := service.addRecurringCalls[0].cwd; got != "/Volumes/Dados/Workspaces/AutoTradersOMQS" {
		t.Fatalf("cwd = %q, want AutoTraders path", got)
	}
}

func TestCronCommandHandler_HandleText_AddRecurringWithTimezone(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)

	_, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron add "0 9 * * *" "daily report"`, "America/Sao_Paulo")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if len(service.addRecurringCalls) != 1 {
		t.Fatalf("expected one recurring add call, got %d", len(service.addRecurringCalls))
	}
	if got := service.addRecurringCalls[0].tzName; got != "America/Sao_Paulo" {
		t.Fatalf("tzName = %q, want America/Sao_Paulo", got)
	}
}

func TestCronCommandHandler_HandleText_AddOnce(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)

	reply, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron once "2026-03-12T09:00:00-03:00" "Lembre-me da daily"`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if len(service.addOnceCalls) != 1 {
		t.Fatalf("expected one once add call, got %d", len(service.addOnceCalls))
	}
	call := service.addOnceCalls[0]
	if call.timestamp != "2026-03-12T09:00:00-03:00" || call.prompt != "Lembre-me da daily" {
		t.Fatalf("unexpected once add args: %#v", call)
	}
	if !strings.Contains(reply, "job-once-1") {
		t.Fatalf("expected reply to include created once job id, got %q", reply)
	}
}

func TestCronCommandHandler_HandleText_ListJobs(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{
		jobs: []cron.CronJob{
			{ID: "job-a", ScheduleType: "cron", CronExpr: "0 8 * * *", Prompt: "job a", Active: true, LastStatus: "idle"},
			{ID: "job-b", ScheduleType: "once", Prompt: "job b", Active: false, LastStatus: "success"},
		},
	}
	handler := NewCronCommandHandler(service)

	reply, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron list`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if len(service.listByOwnerCalls) != 1 || service.listByOwnerCalls[0] != "user-1" {
		t.Fatalf("expected one listByOwner call for user-1, got %#v", service.listByOwnerCalls)
	}
	if !strings.Contains(reply, "job-a") || !strings.Contains(reply, "job-b") {
		t.Fatalf("expected listed jobs in reply, got %q", reply)
	}
}

func TestCronCommandHandler_HandleText_PauseResumeDelete(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)

	if _, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron pause job-a`, ""); err != nil {
		t.Fatalf("pause HandleText() error = %v", err)
	}
	if _, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron resume job-a`, ""); err != nil {
		t.Fatalf("resume HandleText() error = %v", err)
	}
	if _, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron del job-a`, ""); err != nil {
		t.Fatalf("delete HandleText() error = %v", err)
	}

	if len(service.pauseByOwnerCalls) != 1 || service.pauseByOwnerCalls[0].jobID != "job-a" || service.pauseByOwnerCalls[0].userID != "user-1" {
		t.Fatalf("unexpected pause calls: %#v", service.pauseByOwnerCalls)
	}
	if len(service.resumeByOwnerCalls) != 1 || service.resumeByOwnerCalls[0].jobID != "job-a" || service.resumeByOwnerCalls[0].userID != "user-1" {
		t.Fatalf("unexpected resume calls: %#v", service.resumeByOwnerCalls)
	}
	if len(service.deleteByOwnerCalls) != 1 || service.deleteByOwnerCalls[0].jobID != "job-a" || service.deleteByOwnerCalls[0].userID != "user-1" {
		t.Fatalf("unexpected delete calls: %#v", service.deleteByOwnerCalls)
	}
}

func TestCronCommandHandler_HandleText_ReturnsUsageForInvalidCommand(t *testing.T) {
	t.Parallel()

	handler := NewCronCommandHandler(&fakeCronCommandService{})

	reply, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron unknown`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "uso") {
		t.Fatalf("expected usage reply, got %q", reply)
	}
}

func TestCronCommandHandler_HandleText_PropagatesServiceError(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("invalid cron expression")
	service := &fakeCronCommandService{addErr: expectedErr}
	handler := NewCronCommandHandler(service)

	_, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron add "bad expr" "prompt"`, "")
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected service error %v, got %v", expectedErr, err)
	}
}

func TestCronCommandHandler_AddCreatesPendingJob(t *testing.T) {
	ctx := context.Background()
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	handler := NewCronCommandHandler(cron.NewService(store, nil))

	reply, err := handler.HandleText(ctx, "42", 12345, 0, `/cron add "0 9 * * *" "prepare report" --cwd /tmp`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if !strings.Contains(reply, "/cron review") {
		t.Fatalf("creation reply does not point to review: %q", reply)
	}
	jobs, err := store.ListJobsByOwner(ctx, "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].ApprovalRecorded {
		t.Fatal("Telegram-created job started approved")
	}
	due, err := store.ListDueJobs(ctx, time.Now().UTC().Add(7*24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("unapproved Telegram job entered the due queue: %+v", due)
	}
}

func TestCronCommandHandler_HandleText_AddRecurringWithCapabilityGrant(t *testing.T) {
	t.Parallel()

	service := &fakeCronCommandService{}
	handler := NewCronCommandHandler(service)
	_, err := handler.HandleText(context.Background(), "123", 42, 0,
		`/cron add "0 9 * * *" "summarize" --mcp-server notebooklm --mcp-servers vault,other --allow-memory-admin`, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(service.addRecurringCalls) != 1 {
		t.Fatalf("calls = %d", len(service.addRecurringCalls))
	}
	grant := service.addRecurringCalls[0].grant
	want := []string{"notebooklm", "vault", "other"}
	if len(grant.MCPServers) != len(want) {
		t.Fatalf("MCP servers = %v, want %v", grant.MCPServers, want)
	}
	for i := range want {
		if grant.MCPServers[i] != want[i] {
			t.Fatalf("MCP servers = %v, want %v", grant.MCPServers, want)
		}
	}
	if !grant.AllowMemoryAdmin {
		t.Fatal("memory admin grant was not parsed")
	}
}

func TestCronCommandHandler_HandleText_OncePastRunAt(t *testing.T) {
	t.Parallel()

	svc := &fakeCronCommandService{addErr: cron.ErrOneShotRunAtInPast}
	handler := NewCronCommandHandler(svc)
	reply, err := handler.HandleText(context.Background(), "user-1", 12345, 0, `/cron once "2020-01-01T09:00:00Z" "report"`, "")
	if err != nil {
		t.Fatalf("HandleText() error = %v", err)
	}
	if reply != cronPastScheduleMessage {
		t.Fatalf("reply = %q, want %q", reply, cronPastScheduleMessage)
	}
}
