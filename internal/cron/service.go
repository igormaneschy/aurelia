package cron

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/igormaneschy/aurelia/pkg/idgen"
)

// ErrOneShotRunAtInPast indicates a one-shot job was scheduled at or before
// the current time. Such a job could never run — approval refuses at and
// after RunAt — so creation rejects it instead of storing a dead job. This
// covers every creation path: Telegram, CLI and agent-driven.
var ErrOneShotRunAtInPast = errors.New("one-shot run_at is in the past")

type Service struct {
	store Store
	clock Clock
}

func NewService(store Store, clock Clock) *Service {
	if clock == nil {
		clock = realClock{}
	}
	return &Service{store: store, clock: clock}
}

func (s *Service) CreateJob(ctx context.Context, job CronJob) (string, error) {
	if s.store == nil {
		return "", fmt.Errorf("cron store is required")
	}
	job, err := s.prepareForCreate(job)
	if err != nil {
		return "", err
	}
	if err := s.store.CreateJob(ctx, job); err != nil {
		return "", err
	}
	return job.ID, nil
}

// CreateJobWithActivationCard stores the job and queues its activation card
// in one transaction. Only the CLI creation path calls it: Telegram-created
// and startup-registered jobs must never enqueue, so the choice is part of
// the API, not a job field any writer could forge.
func (s *Service) CreateJobWithActivationCard(ctx context.Context, job CronJob) (string, error) {
	if s.store == nil {
		return "", fmt.Errorf("cron store is required")
	}
	job, err := s.prepareForCreate(job)
	if err != nil {
		return "", err
	}
	queue, ok := s.store.(activationCardQueue)
	if !ok {
		return "", fmt.Errorf("cron store cannot queue activation cards")
	}
	if err := queue.CreateJobWithActivationCard(ctx, job); err != nil {
		return "", err
	}
	return job.ID, nil
}

// prepareForCreate validates and normalizes a new job: prompt, cwd, MCP
// grant, identity and next run. Shared by every creation path.
func (s *Service) prepareForCreate(job CronJob) (CronJob, error) {
	if strings.TrimSpace(job.Prompt) == "" {
		return CronJob{}, fmt.Errorf("prompt is required")
	}
	job.Cwd = strings.TrimSpace(job.Cwd)
	if job.Cwd != "" {
		if err := validateCreateCwd(job.Cwd); err != nil {
			return CronJob{}, err
		}
	}
	if job.Cwd == "" {
		job.Cwd = extractCwdFromPrompt(job.Prompt)
	}
	mcpServers, err := normalizeMCPServers(job.MCPServers)
	if err != nil {
		return CronJob{}, fmt.Errorf("invalid MCP server grant: %w", err)
	}
	job.MCPServers = mcpServers
	if job.ID == "" {
		job.ID = idgen.New()
	}
	if job.LastStatus == "" {
		job.LastStatus = "idle"
	}
	job.Active = true
	now := s.clock.Now().UTC()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	job.UpdatedAt = now

	switch strings.ToLower(strings.TrimSpace(job.ScheduleType)) {
	case "cron":
		if strings.TrimSpace(job.CronExpr) == "" {
			return CronJob{}, fmt.Errorf("cron_expr is required for cron jobs")
		}
		nextRunAt, err := computeNextRunInLocation(job.CronExpr, now, job.Timezone)
		if err != nil {
			return CronJob{}, err
		}
		job.NextRunAt = &nextRunAt
	case "once":
		if job.RunAt == nil {
			return CronJob{}, fmt.Errorf("run_at is required for once jobs")
		}
		if !job.RunAt.After(now) {
			return CronJob{}, fmt.Errorf("%w: %s", ErrOneShotRunAtInPast, job.RunAt.Format(time.RFC3339))
		}
		job.NextRunAt = job.RunAt
	default:
		return CronJob{}, fmt.Errorf("unsupported schedule_type %q", job.ScheduleType)
	}
	return job, nil
}

func (s *Service) ListJobs(ctx context.Context, chatID int64) ([]CronJob, error) {
	return s.store.ListJobsByChat(ctx, chatID)
}

// ListJobsByOwner returns all cron jobs owned by the given user.
func (s *Service) ListJobsByOwner(ctx context.Context, ownerUserID string) ([]CronJob, error) {
	return s.store.ListJobsByOwner(ctx, ownerUserID)
}

// DeleteJobByOwner deletes a cron job scoped to the owner. The prefix is
// resolved within the owner's jobs only; another owner's job is reported as
// not found so ownership is not revealed.
func (s *Service) DeleteJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	if strings.TrimSpace(ownerUserID) == "" {
		return fmt.Errorf("owner user id is required to delete a cron job")
	}
	fullID, err := s.store.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	return s.store.DeleteJobByOwnerAndID(ctx, ownerUserID, fullID)
}

// PauseJobByOwner pauses a cron job scoped to the owner.
func (s *Service) PauseJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	if strings.TrimSpace(ownerUserID) == "" {
		return fmt.Errorf("owner user id is required to pause a cron job")
	}
	fullID, err := s.store.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	return s.store.PauseJobByOwnerAndID(ctx, ownerUserID, fullID)
}

// ResumeJobByOwner resumes a cron job scoped to the owner.
func (s *Service) ResumeJobByOwner(ctx context.Context, ownerUserID, jobID string) error {
	if strings.TrimSpace(ownerUserID) == "" {
		return fmt.Errorf("owner user id is required to resume a cron job")
	}
	fullID, err := s.store.ResolveJobIDForOwner(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	return s.store.ResumeJobByOwnerAndID(ctx, ownerUserID, fullID)
}

func newRecurringJob(userID string, chatID int64, threadID int, expr, prompt, cwd, tzName string, grant CapabilityGrant) CronJob {
	return CronJob{
		ID:               idgen.New(),
		OwnerUserID:      userID,
		TargetChatID:     chatID,
		TargetThreadID:   threadID,
		Cwd:              cwd,
		ScheduleType:     "cron",
		CronExpr:         expr,
		Prompt:           prompt,
		Timezone:         tzName,
		MCPServers:       grant.MCPServers,
		AllowMemoryAdmin: grant.AllowMemoryAdmin,
	}
}

// AddRecurringJob creates a cron-scheduled job for the given chat/thread.
func (s *Service) AddRecurringJob(ctx context.Context, userID string, chatID int64, threadID int, expr, prompt, cwd, tzName string, grant CapabilityGrant) (string, error) {
	return s.CreateJob(ctx, newRecurringJob(userID, chatID, threadID, expr, prompt, cwd, tzName, grant))
}

// AddRecurringJobWithActivationCard is the CLI creation path: the job and
// its activation card share one transaction. Telegram and startup callers
// must use AddRecurringJob, which never enqueues.
func (s *Service) AddRecurringJobWithActivationCard(ctx context.Context, userID string, chatID int64, threadID int, expr, prompt, cwd, tzName string, grant CapabilityGrant) (string, error) {
	return s.CreateJobWithActivationCard(ctx, newRecurringJob(userID, chatID, threadID, expr, prompt, cwd, tzName, grant))
}

func newOnceJob(userID string, chatID int64, threadID int, runAt *time.Time, prompt, cwd string, grant CapabilityGrant) CronJob {
	return CronJob{
		ID:               idgen.New(),
		OwnerUserID:      userID,
		TargetChatID:     chatID,
		TargetThreadID:   threadID,
		Cwd:              cwd,
		ScheduleType:     "once",
		RunAt:            runAt,
		Prompt:           prompt,
		MCPServers:       grant.MCPServers,
		AllowMemoryAdmin: grant.AllowMemoryAdmin,
	}
}

func parseRunAtTimestamp(timestamp string) (*time.Time, error) {
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return nil, fmt.Errorf("invalid timestamp %q: %w", timestamp, err)
	}
	return &t, nil
}

// AddOnceJob creates a one-shot job scheduled at the given timestamp for the given chat/thread.
func (s *Service) AddOnceJob(ctx context.Context, userID string, chatID int64, threadID int, timestamp, prompt, cwd string, grant CapabilityGrant) (string, error) {
	runAt, err := parseRunAtTimestamp(timestamp)
	if err != nil {
		return "", err
	}
	return s.CreateJob(ctx, newOnceJob(userID, chatID, threadID, runAt, prompt, cwd, grant))
}

// AddOnceJobWithActivationCard is the CLI creation path: the job and its
// activation card share one transaction. Telegram callers must use
// AddOnceJob, which never enqueues.
func (s *Service) AddOnceJobWithActivationCard(ctx context.Context, userID string, chatID int64, threadID int, timestamp, prompt, cwd string, grant CapabilityGrant) (string, error) {
	runAt, err := parseRunAtTimestamp(timestamp)
	if err != nil {
		return "", err
	}
	return s.CreateJobWithActivationCard(ctx, newOnceJob(userID, chatID, threadID, runAt, prompt, cwd, grant))
}
