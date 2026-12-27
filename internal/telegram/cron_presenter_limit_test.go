package telegram

import (
	"strings"
	"testing"
	"time"
)

// A task above the display limit withholds Ativar, so the card must say why.
// The task is sized to fit the Telegram bound: only the display limit is
// what withholds Ativar here.
func TestRenderCronConfirmation_DisplayLimitShowsTooLongNote(t *testing.T) {
	t.Parallel()

	job := activationTestJob("job-over-display")
	job.Prompt = strings.Repeat("tarefa ", 502) // 3514 bytes: over the display limit
	v := cronViewData{Job: job, Now: time.Now(), Loc: time.UTC, TZName: "UTC",
		HereChatID: 500, HereThreadID: 7,
		Review: activationTestReview(job, "abababababababab", "tok", "execute_safe")}
	if cronTaskFitsBudget(v, cronTelegramMessageLimit) {
		t.Fatal("setup: a task over the display limit must withhold Ativar")
	}
	text := renderCronConfirmation(v, cronConfirmCreatedPending)
	if len(text) >= cronTelegramMessageLimit {
		t.Fatalf("setup: the card must fit the Telegram bound so only the display limit applies, got %d", len(text))
	}
	if !strings.Contains(text, cronTaskTooLongNote) {
		t.Errorf("withheld Ativar must be explained by the too-long note, got %q", text)
	}
	if strings.Contains(text, "tarefa tarefa tarefa") {
		t.Error("the over-limit task must not be shown in full")
	}
}
