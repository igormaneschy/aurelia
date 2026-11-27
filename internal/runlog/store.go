package runlog

import (
	"context"
	"time"
)

// Store persists run lifecycle events for observability and checkpointing.
type Store interface {
	// Start creates a new run journal entry with status=running.
	Start(ctx context.Context, record RunRecord) error

	// Update applies partial updates to an existing run by RunID.
	Update(ctx context.Context, update RunUpdate) error

	// Complete transitions a run to a terminal status, persisting checkpoint,
	// error, and optional tool_summary in a single write.
	Complete(ctx context.Context, runID string, status RunStatus, checkpoint, errMsg, toolSummary string) error

	// MarkStaleRunsInterrupted transitions every row still in status=running
	// that started BEFORE the given cutoff to status=interrupted. Called at
	// daemon startup with cutoff = boot time: any row still running after a
	// restart is stale by definition (the process that owned it is gone),
	// while rows started after boot (e.g. cron jobs racing the reconcile)
	// must never be touched. The terminal status is interrupted — the run did
	// not fail, it was cut off.
	// Returns the number of rows updated.
	MarkStaleRunsInterrupted(ctx context.Context, before time.Time) (int64, error)

	// RecordEvents persists multiple timeline events in one transaction.
	// Best-effort: errors are logged by callers, never block the pipeline.
	RecordEvents(ctx context.Context, events []RunEvent) error

	// Prune deletes terminal runs older than opts.OlderThan and their events.
	// Running runs are preserved regardless of age.
	Prune(ctx context.Context, opts PruneOptions) (PruneResult, error)

	// Latest returns the most recent run for a given chat/thread, or nil if none.
	// It is deliberately chat-wide (any user, including legacy user_id=0 rows):
	// callers must choose it explicitly for owner/chat-wide diagnostics.
	// User-facing state (prompt recovery, /status, Desktop panels) must use
	// LatestForUser instead so another user's checkpoint can never leak.
	Latest(ctx context.Context, chatID int64, threadID int) (*RunRecord, error)

	// LatestForUser returns the most recent run made by the given user in a
	// chat/thread, or nil if none. Legacy rows (user_id=0) are never matched:
	// an unattributed row cannot safely become a user's state. When userID is
	// 0 no row matches by contract.
	LatestForUser(ctx context.Context, chatID int64, threadID int, userID int64) (*RunRecord, error)

	// RecordEvent persists a single run event to the timeline.
	// Best-effort: errors are logged, never block the caller.
	RecordEvent(ctx context.Context, ev RunEvent) error

	// ListEvents returns all events for a run, ordered by timestamp ascending.
	ListEvents(ctx context.Context, runID string) ([]RunEvent, error)

	// GetRun returns a single run by RunID, or nil if not found.
	GetRun(ctx context.Context, runID string) (*RunRecord, error)

	// ListRuns returns recent runs matching optional filters.
	// Limit caps the result set (default 20). When chatID is non-zero,
	// results are scoped to that chat. Results are ordered by started_at DESC.
	ListRuns(ctx context.Context, chatID int64, limit int) ([]RunRecord, error)

	// Metrics returns aggregate operational metrics over a time window.
	Metrics(ctx context.Context, filter MetricsFilter) (*MetricsResult, error)

	// GetLastOutboundMessage returns the chat_id, thread_id, and outbound_message_id
	// of the most recent run that has a non-zero outbound_message_id for the given
	// session_file. Returns chatID=0, threadID=0, messageID=0 if not found.
	GetLastOutboundMessage(ctx context.Context, sessionFile string) (chatID int64, threadID int, messageID int64, err error)

	// Close releases the store's resources.
	Close() error
}

// CheckpointClearer is optionally implemented by stores that can drop the
// latest checkpoint after an explicit conversation reset.
type CheckpointClearer interface {
	ClearLatestCheckpoint(ctx context.Context, chatID int64, threadID int) error
}

// AtomicCompletionStore is an optional capability implemented by stores that
// can commit the terminal run row and its pending timeline events together.
// SQLiteStore is the production implementation. Generic stores may use the
// Store methods as a best-effort fallback when this capability is absent.
type AtomicCompletionStore interface {
	CompleteWithEvents(ctx context.Context, runID string, status RunStatus, checkpoint, errMsg, toolSummary string, agg CompletionAggregates, events []RunEvent) error
}

// AggregateCompletionStore is the older atomic terminal capability retained
// for generic test stores and non-SQLite backends that can commit aggregates
// with the terminal row but do not own the pending timeline transaction.
type AggregateCompletionStore interface {
	CompleteWithAggregates(ctx context.Context, runID string, status RunStatus, checkpoint, errMsg, toolSummary string, agg CompletionAggregates) error
}
