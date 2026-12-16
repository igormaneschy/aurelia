package cron

import (
	"context"
	"database/sql"
	"time"
)

// CronJob represents a scheduled job.
type CronJob struct {
	ID                 string
	OwnerUserID        string
	TargetChatID       int64
	TargetThreadID     int    // 0 for non-forum chats (backward-compatible default)
	AgentName          string // agent from registry to execute this job
	Cwd                string // working directory used by PI tools for this job
	ScheduleType       string
	CronExpr           string
	RunAt              *time.Time
	Prompt             string
	MCPServers         []string // explicit MCP server grant; empty = no MCP
	AllowMemoryAdmin   bool     // explicit opt-in; effective only with the privileged profile
	Active             bool
	Timezone           string // IANA timezone for recurring cron; empty = UTC
	LastRunAt          *time.Time
	NextRunAt          *time.Time
	LastStatus         string
	LastError          string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ApprovalRecorded   bool // derived from the store; current policy is checked at dispatch
	reviewRevision     int64
	definitionRevision int64
}

// CapabilityGrant is the explicit, non-profile capability surface a job may
// request. It is part of the reviewed definition and must be supplied on
// creation and when refreshing scheduled agents.
type CapabilityGrant struct {
	MCPServers       []string
	AllowMemoryAdmin bool
}

// Delivery outcome values recorded in CronExecution.DeliveryStatus.
// The empty string means unknown, not attempted, or a legacy row.
const (
	DeliveryStatusSuccess = "success"
	DeliveryStatusFailed  = "failed"
	DeliveryStatusSkipped = "skipped"
	// DeliveryStatusIgnored means a delivery target exists but the run
	// produced no content to send (empty successful output).
	DeliveryStatusIgnored = "ignored"
)

// ExecutionMetricsVersion is the only per-execution metrics schema this
// package records. Rows with any other version are treated as unknown.
const ExecutionMetricsVersion = 1

// Execution status values recorded in CronExecution.Status and CronJob.LastStatus.
const (
	ExecutionStatusRunning     = "running"
	ExecutionStatusSuccess     = "success"
	ExecutionStatusFailed      = "failed"
	ExecutionStatusInterrupted = "interrupted"
)

// CronExecution records the result of a job run.
type CronExecution struct {
	ID             string
	JobID          string
	StartedAt      time.Time
	FinishedAt     *time.Time
	Status         string
	OutputSummary  string
	ErrorMessage   string
	DeliveryStatus string
	DeliveryError  string
	SessionID      string
	CostUSD        float64
	MetricsVersion int
	Turns          int
	InputTokens    int
	OutputTokens   int
}

// UsageKnown reports whether this execution has verified per-execution
// consumption metrics. Legacy rows (and runs without a verified delta) have
// MetricsVersion 0 and must be reported as unknown, never estimated.
func (e CronExecution) UsageKnown() bool {
	return e.MetricsVersion == ExecutionMetricsVersion
}

// TotalTokens returns input+output tokens (excluding cache) only when the
// execution's usage is known.
func (e CronExecution) TotalTokens() (int, bool) {
	if !e.UsageKnown() {
		return 0, false
	}
	return e.InputTokens + e.OutputTokens, true
}

// ExecutionResult holds the output and metadata from a job execution.
type ExecutionResult struct {
	Output         string
	SessionID      string
	CostUSD        float64
	MetricsVersion int
	Turns          int
	InputTokens    int
	OutputTokens   int
	DeliveryStatus string
	DeliveryError  string
}

// Store persists cron jobs and executions.
type Store interface {
	CreateJob(ctx context.Context, job CronJob) error
	UpdateJob(ctx context.Context, job CronJob) error
	DeleteJob(ctx context.Context, jobID string) error
	GetJob(ctx context.Context, jobID string) (*CronJob, error)
	ResolveJobIDForOwner(ctx context.Context, ownerUserID, prefix string) (string, error)
	ListJobsByChat(ctx context.Context, chatID int64) ([]CronJob, error)
	ListJobsByOwner(ctx context.Context, ownerUserID string) ([]CronJob, error)
	GetJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) (*CronJob, error)
	DeleteJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error
	PauseJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error
	ResumeJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error
	ListDueJobs(ctx context.Context, now time.Time, limit int) ([]CronJob, error)
	RecordExecution(ctx context.Context, exec CronExecution) error
	RecordExecutionTx(ctx context.Context, tx *sql.Tx, exec CronExecution) error
	UpdateExecutionTx(ctx context.Context, tx *sql.Tx, exec CronExecution) error
	DeleteExecution(ctx context.Context, executionID string) error
	ReconcileStaleExecutions(ctx context.Context, now time.Time) (int, error)
	UpdateJobTx(ctx context.Context, tx *sql.Tx, job CronJob) error
	WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error
	ListExecutionsByJob(ctx context.Context, jobID string) ([]CronExecution, error)
}

// Runtime executes a cron job and returns its result.
type Runtime interface {
	ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error)
}

// Clock abstracts time for testing.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time {
	return time.Now().UTC()
}

// SchedulerConfig configures the cron scheduler.
type SchedulerConfig struct {
	PollInterval time.Duration
	// Concurrency bounds how many due jobs may run at the same time.
	// Values <= 0 default to 2.
	Concurrency int
}
