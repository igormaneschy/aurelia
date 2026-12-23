package telegram

import (
	"testing"
	"time"
)

func TestFormatCronSchedulePT_Once(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skipf("timezone database unavailable: %v", err)
	}
	now := time.Date(2026, 5, 16, 20, 0, 0, 0, loc)
	cases := []struct {
		runAt string
		want  string
	}{
		{"2026-05-16T22:00:00-03:00", "hoje às 22:00"},
		{"2026-05-17T09:00:00-03:00", "amanhã às 09:00"},
		{"2026-05-20T09:00:00-03:00", "20/05 às 09:00"},
		{"2027-01-02T09:00:00-03:00", "02/01/2027 às 09:00"},
		{"not-a-timestamp", cronScheduleFallbackOnce},
	}
	for _, tc := range cases {
		got := formatCronSchedulePT(cronScheduleText{Type: "once", RunAt: tc.runAt}, now, loc)
		if got != tc.want {
			t.Errorf("runAt %q: got %q, want %q", tc.runAt, got, tc.want)
		}
	}
	// A nil location means UTC.
	utcNow := time.Date(2026, 5, 16, 20, 0, 0, 0, time.UTC)
	if got := formatCronSchedulePT(cronScheduleText{Type: "once", RunAt: "2026-05-17T09:00:00Z"}, utcNow, nil); got != "amanhã às 09:00" {
		t.Errorf("nil loc: got %q, want %q", got, "amanhã às 09:00")
	}
}

func TestFormatCronSchedulePT_Recurring(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		expr string
		want string
	}{
		{"0 9 * * *", "todos os dias às 09:00"},
		{"30 18 * * *", "todos os dias às 18:30"},
		{"0 10 * * 1", "toda segunda-feira às 10:00"},
		{"0 10 * * 1,3", "toda segunda-feira e quarta-feira às 10:00"},
		{"0 10 * * 1,3,5", "toda segunda-feira, quarta-feira e sexta-feira às 10:00"},
		{"0 8 * * 1-5", "de segunda-feira a sexta-feira às 08:00"},
		{"0 9 * * 0", "toda domingo às 09:00"},
		{"0 9 * * 7", "toda domingo às 09:00"},
		{"30 8 1 * *", "todo dia 1 do mês às 08:30"},
		{"*/5 * * * *", "a cada 5 minutos"},
		{"0 */2 * * *", "a cada 2 horas"},
		{"30 */2 * * *", "a cada 2 horas, no minuto 30"},
		// Whole-week ranges read as every day; reversed ranges fall back.
		{"0 9 * * 0-7", "todos os dias às 09:00"},
		{"0 9 * * 1-7", "todos os dias às 09:00"},
		{"0 9 * * 0-6", "todos os dias às 09:00"},
		{"0 9 * * 5-1", cronScheduleFallbackRecurring},
		// Safe fallbacks: the raw cron must never reach the user.
		{"61 9 * * *", cronScheduleFallbackRecurring},
		{"*/1 * * * *", cronScheduleFallbackRecurring},
		{"0 9 1 3 *", cronScheduleFallbackRecurring},
		{"0 9 * * 1-3,5", cronScheduleFallbackRecurring},
		{"0 9 * * 8", cronScheduleFallbackRecurring},
		{"garbage", cronScheduleFallbackRecurring},
	}
	for _, tc := range cases {
		got := formatCronSchedulePT(cronScheduleText{Type: "cron", CronExpr: tc.expr}, now, time.UTC)
		if got != tc.want {
			t.Errorf("expr %q: got %q, want %q", tc.expr, got, tc.want)
		}
		if got == tc.expr {
			t.Errorf("expr %q: formatter returned the raw cron", tc.expr)
		}
	}
}
