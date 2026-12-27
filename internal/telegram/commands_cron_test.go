package telegram

import (
	"testing"
	"time"
)

func onceParsed(prompt string) *cronCreateParsed {
	return &cronCreateParsed{Type: "once", RunAt: "2026-05-17T09:00:00Z", Prompt: prompt}
}

func TestValidateCronLLMParse_MissingTask(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	// Empty, blank and scheduling-only tasks are refused with the
	// missing-task message — distinct from the ambiguous-schedule one.
	for _, task := range []string{"", "   ", "amanhã", "9h", "todo dia"} {
		msg := "me lembra amanhã às 9h " + task
		if got := validateCronLLMParse(msg, onceParsed(task), now, ""); got != cronLLMMissingTaskMessage {
			t.Errorf("task %q: got %q, want missing-task message", task, got)
		}
	}
	if got := validateCronLLMParse("me lembra amanhã às 9h revisar", nil, now, ""); got != cronLLMAmbiguousMessage {
		t.Errorf("nil parse: got %q, want ambiguous message", got)
	}
}

func TestValidateCronLLMParse_RejectsAndInvalidSchedule(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	reject := &cronCreateParsed{Type: cronTypeReject}
	if got := validateCronLLMParse("me lembra amanhã às 9h revisar", reject, now, ""); got != cronLLMAmbiguousMessage {
		t.Errorf("explicit reject: got %q, want ambiguous message", got)
	}
	// Partial-word tasks are not literal portions.
	bad := onceParsed("evisar emails")
	if got := validateCronLLMParse("me lembra amanhã às 9h revisar emails", bad, now, ""); got != cronLLMAmbiguousMessage {
		t.Errorf("partial word: got %q, want ambiguous message", got)
	}
	// An invalid cron expression or non-RFC3339 run_at gets the rephrase
	// message, not a raw command error from the service.
	badCron := &cronCreateParsed{Type: "cron", CronExpr: "61 9 * * *", Prompt: "revisar emails"}
	if got := validateCronLLMParse("todo dia às 9h revisar emails", badCron, now, ""); got != cronLLMAmbiguousMessage {
		t.Errorf("invalid cron_expr: got %q, want ambiguous message", got)
	}
	badRunAt := &cronCreateParsed{Type: "once", RunAt: "amanha de manha", Prompt: "revisar emails"}
	if got := validateCronLLMParse("me lembra amanhã revisar emails", badRunAt, now, ""); got != cronLLMAmbiguousMessage {
		t.Errorf("invalid run_at: got %q, want ambiguous message", got)
	}
}

func TestValidateCronLLMParse_CompleteExtraction(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		msg    string
		parsed *cronCreateParsed
	}{
		{
			// Task after the schedule.
			name:   "task after schedule",
			msg:    "me lembra amanhã às 15h de fazer deploy",
			parsed: onceParsed("fazer deploy"),
		},
		{
			// Task before the schedule.
			name:   "task before schedule",
			msg:    "fazer deploy amanhã às 15h",
			parsed: onceParsed("fazer deploy"),
		},
		{
			name:   "recurring with valid expr",
			msg:    "agenda todo dia às 9h revisar emails",
			parsed: &cronCreateParsed{Type: "cron", CronExpr: "0 9 * * *", Prompt: "revisar emails"},
		},
	}
	for _, tc := range cases {
		if got := validateCronLLMParse(tc.msg, tc.parsed, now, ""); got != "" {
			t.Errorf("%s: got %q, want pass", tc.name, got)
		}
		if tc.parsed.NeedsActivation {
			t.Errorf("%s: complete extraction must not need activation", tc.name)
		}
	}
}

func TestValidateCronLLMParse_EveryNScheduleComplete(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	// "a cada 2 horas" is scheduling vocabulary (cada + horas): the
	// extraction is complete and must not be flagged for activation.
	parsed := &cronCreateParsed{Type: "cron", CronExpr: "0 */2 * * *", Prompt: "revisar emails"}
	msg := "a cada 2 horas revisar emails"
	if got := validateCronLLMParse(msg, parsed, now, ""); got != "" {
		t.Errorf("every-N schedule: got %q, want pass", got)
	}
	if parsed.NeedsActivation {
		t.Error(`"a cada 2 horas" must not need activation`)
	}
}

func TestValidateCronLLMParse_IncompleteNeedsActivation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	// A dropped negation: "não" is not scheduling vocabulary, so the parse
	// is flagged — never auto-approved on the truncated task.
	dropped := onceParsed("apague os logs")
	msg := "me lembra amanhã às 9h não apague os logs"
	if got := validateCronLLMParse(msg, dropped, now, ""); got != "" {
		t.Errorf("dropped 'não': got %q, want no refusal", got)
	}
	if !dropped.NeedsActivation {
		t.Error("dropped 'não' must set NeedsActivation")
	}
	// A dropped second clause.
	clause := onceParsed("revisar emails")
	msg = "me lembra amanhã às 9h revisar emails e fazer deploy"
	if got := validateCronLLMParse(msg, clause, now, ""); got != "" {
		t.Errorf("dropped clause: got %q, want no refusal", got)
	}
	if !clause.NeedsActivation {
		t.Error("dropped clause must set NeedsActivation")
	}
}

func TestParseCronCreateResponse_NeedsActivationNeverFromJSON(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		`{"type":"once","run_at":"2026-05-17T09:00:00Z","prompt":"x","needs_activation":true}`,
		`{"type":"once","run_at":"2026-05-17T09:00:00Z","prompt":"x","NeedsActivation":true}`,
	} {
		parsed, err := parseCronCreateResponse(raw)
		if err != nil {
			t.Fatalf("parse error for %s: %v", raw, err)
		}
		if parsed.NeedsActivation {
			t.Errorf("LLM JSON set NeedsActivation for %s", raw)
		}
	}
}

func TestParseCronCreateResponse_Reject(t *testing.T) {
	t.Parallel()

	// An explicit refusal is a valid response shape, not a parse error.
	parsed, err := parseCronCreateResponse(`{"type":"reject"}`)
	if err != nil {
		t.Fatalf("reject response must parse, got error %v", err)
	}
	if parsed.Type != cronTypeReject {
		t.Fatalf("type = %q, want %q", parsed.Type, cronTypeReject)
	}
}
