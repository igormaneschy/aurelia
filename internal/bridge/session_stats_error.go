package bridge

import (
	"errors"
	"fmt"
)

// SessionStatsKind classifies a get-session-stats failure. Callers choose
// their guidance from the kind; it never carries raw bridge text.
type SessionStatsKind string

const (
	// SessionStatsMissing: the stored session cannot be resumed (structured
	// session_resume_missing code, or an empty result). Only this kind may
	// recommend starting a new session.
	SessionStatsMissing SessionStatsKind = "missing"
	// SessionStatsUnsupported: the bridge rejected the command. No path
	// produces it yet: an uncoded bridge rejection cannot be told apart from
	// other errors without parsing text.
	SessionStatsUnsupported SessionStatsKind = "unsupported"
	// SessionStatsTransient: a timeout, cancellation or stream/process loss
	// that a retry may resolve.
	SessionStatsTransient SessionStatsKind = "transient"
	// SessionStatsProtocol: an unreadable or unexpected response, or a local
	// request failure. Never retried.
	SessionStatsProtocol SessionStatsKind = "protocol"
)

// SessionStatsError is the typed get-session-stats failure. Err keeps the
// cause, so errors.Is still reaches context.DeadlineExceeded and Canceled.
type SessionStatsError struct {
	Kind SessionStatsKind
	Err  error
}

func (e *SessionStatsError) Error() string {
	return fmt.Sprintf("bridge: get-session-stats %s: %v", e.Kind, e.Err)
}

func (e *SessionStatsError) Unwrap() error { return e.Err }

func statsError(kind SessionStatsKind, cause error) error {
	return &SessionStatsError{Kind: kind, Err: cause}
}

// SessionStatsKindOf returns the kind of a stats failure. Untyped errors and
// nil map to protocol, the non-retryable default.
func SessionStatsKindOf(err error) SessionStatsKind {
	var se *SessionStatsError
	if errors.As(err, &se) {
		return se.Kind
	}
	return SessionStatsProtocol
}

// SessionStatsMessage returns the user-facing text for a stats failure. The
// texts are fixed: they never include paths, bridge output or the cause.
func SessionStatsMessage(err error) string {
	switch SessionStatsKindOf(err) {
	case SessionStatsMissing:
		return "📊 A sessão armazenada não tem estatísticas disponíveis e não pode ser retomada. Use /new para iniciar uma nova sessão; o histórico anterior não é apagado."
	case SessionStatsTransient:
		return "📊 Não consegui ler o uso da sessão agora. Tente novamente em instantes."
	case SessionStatsUnsupported:
		return "📊 O uso da sessão não está disponível nesta versão."
	default:
		return "📊 A resposta de uso da sessão não pôde ser lida."
	}
}
