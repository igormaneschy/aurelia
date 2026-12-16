package pipeline

import (
	"context"

	"github.com/igormaneschy/aurelia/internal/runlog"
)

// DeliveryState is the shared outbound delivery state persisted in the runlog.
type DeliveryState = runlog.DeliveryState

const (
	DeliveryStateNone      = runlog.DeliveryStateNone
	DeliveryStatePending   = runlog.DeliveryStatePending
	DeliveryStateDelivered = runlog.DeliveryStateDelivered
	DeliveryStateFailed    = runlog.DeliveryStateFailed
	DeliveryStatePartial   = runlog.DeliveryStatePartial
	DeliveryStateUncertain = runlog.DeliveryStateUncertain
)

// DeliveryRequest carries the conversation scope and generated text to a
// transport adapter that can report partial delivery progress.
type DeliveryRequest struct {
	ChatID   int64
	ThreadID int
	UserID   int64
	RunID    string
	Text     string
}

// DeliveryResult reports how many parts of a generated response were
// confirmed by the transport. ConfirmedParts is the 1-based index of the last
// confirmed part (0 when none was confirmed). Uncertain marks acceptance that
// could not be determined, so recovery must ask for confirmation first.
type DeliveryResult struct {
	State             DeliveryState
	TotalParts        int
	ConfirmedParts    int
	Uncertain         bool
	Reason            string
	OutboundMessageID int64
}

// Complete reports whether every part was confirmed without uncertainty.
func (r DeliveryResult) Complete() bool {
	if r.Uncertain {
		return false
	}
	switch r.State {
	case DeliveryStateDelivered:
		return true
	case DeliveryStateFailed, DeliveryStatePartial, DeliveryStateUncertain:
		return false
	default:
		return r.TotalParts > 0 && r.ConfirmedParts >= r.TotalParts
	}
}

// DeliveryOutput is an optional Output capability implemented by adapters that
// can honor the run context and return partial delivery results. Adapters that
// only implement Output keep the legacy SendReply path (local clients are
// preserved).
type DeliveryOutput interface {
	SendReplyWithContext(ctx context.Context, req DeliveryRequest) (DeliveryResult, error)
}

func normalizeDeliveryResult(r DeliveryResult, err error) DeliveryResult {
	if r.TotalParts <= 0 {
		r.TotalParts = 1
	}
	if r.ConfirmedParts < 0 {
		r.ConfirmedParts = 0
	}
	if r.ConfirmedParts > r.TotalParts {
		r.ConfirmedParts = r.TotalParts
	}
	if r.Uncertain && r.State != DeliveryStateUncertain {
		r.State = DeliveryStateUncertain
	}
	if r.State == DeliveryStateDelivered && err != nil {
		if r.ConfirmedParts > 0 {
			r.State = DeliveryStatePartial
		} else {
			r.State = DeliveryStateFailed
		}
	}
	if r.State == "" {
		switch {
		case err == nil && r.ConfirmedParts >= r.TotalParts:
			r.State = DeliveryStateDelivered
		case r.ConfirmedParts > 0:
			r.State = DeliveryStatePartial
		default:
			r.State = DeliveryStateFailed
		}
	}
	if r.Reason == "" && err != nil {
		r.Reason = "send_failed"
	}
	if r.Reason != "" {
		r.Reason = sanitizeForPersistence(r.Reason, 128)
	}
	return r
}
