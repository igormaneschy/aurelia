package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// errStreamClosedBeforeTerminal marks a request stream that closed without a
// terminal event, as happens when the bridge process exits mid-request.
var errStreamClosedBeforeTerminal = errors.New("bridge: stream closed before a terminal event")

// sessionStatsMaxRetries bounds automatic retries of transient failures.
// Attempts share the caller's context, so its budget is never extended.
const sessionStatsMaxRetries = 2

// sessionStatsRetryBackoff is the base pause before a retry; it grows by one
// step per failed attempt and stays in milliseconds.
const sessionStatsRetryBackoff = 10 * time.Millisecond

// retrySessionStats runs attempt until it succeeds, fails non-transiently, or
// the retry budget or the context is exhausted.
func retrySessionStats(ctx context.Context, attempt func(context.Context) (*SessionStats, error)) (*SessionStats, error) {
	for failed := 0; ; failed++ {
		stats, err := attempt(ctx)
		if err == nil {
			return stats, nil
		}
		if SessionStatsKindOf(err) != SessionStatsTransient || failed >= sessionStatsMaxRetries || ctx.Err() != nil {
			return nil, err
		}
		if waitErr := waitStatsBackoff(ctx, sessionStatsRetryBackoff*time.Duration(failed+1)); waitErr != nil {
			return nil, statsError(SessionStatsTransient, waitErr)
		}
	}
}

func waitStatsBackoff(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// getSessionStatsOnce performs one get-session-stats round trip.
func (b *Bridge) getSessionStatsOnce(ctx context.Context, opts RequestOptions) (*SessionStats, error) {
	ev, err := b.ExecuteSync(ctx, Request{
		Command: "get-session-stats",
		Options: stripHeavyOptions(opts),
	})
	if err != nil {
		return nil, statsError(statsTransportKind(err), err)
	}
	if !ev.IsTerminal() {
		// executeSync returns a non-terminal event only when the stream closed
		// before a terminal one: the bridge process died mid-request.
		return nil, statsError(SessionStatsTransient, errStreamClosedBeforeTerminal)
	}
	return parseSessionStatsEvent(ev)
}

// statsTransportKind classifies a failure returned by ExecuteSync. Only
// timeouts, cancellations and stream or process loss are transient. Local
// request failures (validation, marshal, size) and any other transport
// error are protocol and are not retried.
func statsTransportKind(err error) SessionStatsKind {
	for _, transient := range []error{
		context.DeadlineExceeded,
		context.Canceled,
		errTooManyStreams,
		errProcessExitedWithoutEvents,
	} {
		if errors.Is(err, transient) {
			return SessionStatsTransient
		}
	}
	return SessionStatsProtocol
}

// parseSessionStatsEvent maps the terminal event of get-session-stats. Only
// the structured resume code selects missing; other error events are protocol.
func parseSessionStatsEvent(ev *Event) (*SessionStats, error) {
	switch {
	case ev.Type == "error" && ev.Code == CodeSessionResumeMissing:
		return nil, statsError(SessionStatsMissing, errors.New(ev.Message))
	case ev.Type == "error":
		return nil, statsError(SessionStatsProtocol, errors.New(ev.Message))
	case ev.Type != "result":
		return nil, statsError(SessionStatsProtocol, fmt.Errorf("unexpected event %q", ev.Type))
	case ev.Content == "":
		return nil, statsError(SessionStatsMissing, errors.New("empty stats content"))
	}
	var stats SessionStats
	if err := json.Unmarshal([]byte(ev.Content), &stats); err != nil {
		return nil, statsError(SessionStatsProtocol, fmt.Errorf("parse: %w", err))
	}
	return &stats, nil
}
