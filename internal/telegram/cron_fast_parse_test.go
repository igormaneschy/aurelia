package telegram

import (
	"testing"
	"time"
)

// parseOrFatal returns the parsed schedule or fails the test on a rejection
// or a missed pattern.
func parseOrFatal(t *testing.T, in string, now time.Time) *cronCreateParsed {
	t.Helper()
	out := cronFastParse(in, now)
	if out.rejected != "" {
		t.Fatalf("%q: unexpected rejection %q", in, out.rejected)
	}
	if out.parsed == nil {
		t.Fatalf("%q: expected match, got no outcome", in)
	}
	return out.parsed
}

func TestCronFastParse_Daily(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in       string
		wantExpr string
		wantPrm  string
	}{
		{"agenda todo dia às 9h revisar emails", "0 9 * * *", "revisar emails"},
		{"agendar todo dia 8h tomar café", "0 8 * * *", "tomar café"},
		{"diariamente às 18h30 verificar logs", "30 18 * * *", "verificar logs"},
		{"todos os dias 7:15 alongar", "15 7 * * *", "alongar"},
		{"agenda todo dia às 9h de revisar emails", "0 9 * * *", "revisar emails"},
	}
	for _, tc := range cases {
		got := parseOrFatal(t, tc.in, now)
		if got.Type != "cron" {
			t.Errorf("%q: expected type cron, got %q", tc.in, got.Type)
		}
		if got.CronExpr != tc.wantExpr {
			t.Errorf("%q: cron_expr = %q, want %q", tc.in, got.CronExpr, tc.wantExpr)
		}
		if got.Prompt != tc.wantPrm {
			t.Errorf("%q: prompt = %q, want %q", tc.in, got.Prompt, tc.wantPrm)
		}
	}
}

func TestCronFastParse_Weekly(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in       string
		wantExpr string
		wantPrm  string
	}{
		{"agenda toda segunda às 10h standup", "0 10 * * 1", "standup"},
		{"toda sexta-feira às 17h retro", "0 17 * * 5", "retro"},
		{"agendar toda quarta 14h30 sync com time", "30 14 * * 3", "sync com time"},
		{"todas as terças às 8h café", "0 8 * * 2", "café"},
	}
	for _, tc := range cases {
		got := parseOrFatal(t, tc.in, now)
		if got.CronExpr != tc.wantExpr {
			t.Errorf("%q: cron_expr = %q, want %q", tc.in, got.CronExpr, tc.wantExpr)
		}
		if got.Prompt != tc.wantPrm {
			t.Errorf("%q: prompt = %q, want %q", tc.in, got.Prompt, tc.wantPrm)
		}
	}
}

func TestCronFastParse_Tomorrow(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	got := parseOrFatal(t, "me lembra amanhã às 15h de fazer deploy", now)
	if got.Type != "once" {
		t.Fatalf("expected type once, got %q", got.Type)
	}
	parsed, err := time.Parse(time.RFC3339, got.RunAt)
	if err != nil {
		t.Fatalf("invalid RunAt %q: %v", got.RunAt, err)
	}
	if parsed.Day() != 17 || parsed.Hour() != 15 || parsed.Minute() != 0 {
		t.Fatalf("expected 2026-05-17 15:00, got %v", parsed)
	}
	if got.Prompt != "fazer deploy" {
		t.Fatalf("prompt = %q, want %q", got.Prompt, "fazer deploy")
	}
}

func TestCronFastParse_Today(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 9, 0, 0, 0, time.UTC)
	got := parseOrFatal(t, "me lembre hoje às 18h30 desligar máquina", now)
	parsed, _ := time.Parse(time.RFC3339, got.RunAt)
	if parsed.Day() != 16 || parsed.Hour() != 18 || parsed.Minute() != 30 {
		t.Fatalf("expected 2026-05-16 18:30, got %v", parsed)
	}
	if got.Prompt != "desligar máquina" {
		t.Fatalf("prompt = %q, want %q", got.Prompt, "desligar máquina")
	}
}

func TestCronFastParse_Relative(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want time.Duration
		prm  string
	}{
		{"daqui 30 minutos tomar água", 30 * time.Minute, "tomar água"},
		{"daqui a 2 horas revisar PR", 2 * time.Hour, "revisar PR"},
		{"em 45 min sair", 45 * time.Minute, "sair"},
		{"em 3 h checar deploy", 3 * time.Hour, "checar deploy"},
		{"agenda daqui 10 min levantar", 10 * time.Minute, "levantar"},
	}
	for _, tc := range cases {
		got := parseOrFatal(t, tc.in, now)
		if got.Type != "once" {
			t.Errorf("%q: expected once, got %q", tc.in, got.Type)
		}
		parsed, _ := time.Parse(time.RFC3339, got.RunAt)
		if !parsed.Equal(now.Add(tc.want)) {
			t.Errorf("%q: RunAt = %v, want %v", tc.in, parsed, now.Add(tc.want))
		}
		if got.Prompt != tc.prm {
			t.Errorf("%q: prompt = %q, want %q", tc.in, got.Prompt, tc.prm)
		}
	}
}

// TestCronFastParse_PreservesTaskFidelity proves the stored task is the
// user's literal text: case, accents (NFC and NFD), paths and URLs survive
// the accent-insensitive matching normalization (design decision 7).
func TestCronFastParse_PreservesTaskFidelity(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	nfdCafe := "cafe" + "\u0301" // NFD: base "e" + combining acute
	cases := []struct {
		in   string
		want string
	}{
		{"agenda todo dia às 9h Revisar ÁGUIA em https://ex.com/a?b=C", "Revisar ÁGUIA em https://ex.com/a?b=C"},
		{"me lembra amanhã às 9h revisar " + nfdCafe, "revisar " + nfdCafe},
		{"agendar todo dia 8h ler /Volumes/Dados/Notas.txt", "ler /Volumes/Dados/Notas.txt"},
	}
	for _, tc := range cases {
		got := parseOrFatal(t, tc.in, now)
		if got.Prompt != tc.want {
			t.Errorf("%q: prompt = %q, want %q", tc.in, got.Prompt, tc.want)
		}
	}
}

func TestCronFastParse_RejectsInvalidTime(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	// A recognized pattern with an impossible time must be rejected, not
	// handed to the LLM for guessing.
	for _, in := range []string{
		"todo dia às 25h fazer X",
		"todo dia às 12h99 fazer X",
		"me lembra hoje às 25h fazer X",
	} {
		out := cronFastParse(in, now)
		if out.rejected != cronInvalidTimeMessage {
			t.Errorf("%q: rejected = %q, want %q", in, out.rejected, cronInvalidTimeMessage)
		}
		if out.parsed != nil {
			t.Errorf("%q: expected no parsed schedule", in)
		}
	}
}

func TestCronFastParse_RejectsPastOneShot(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 10, 0, 0, 0, time.UTC)
	out := cronFastParse("me lembra hoje às 8h revisar emails", now)
	if out.rejected != cronPastScheduleMessage {
		t.Fatalf("rejected = %q, want %q", out.rejected, cronPastScheduleMessage)
	}
	if out.parsed != nil {
		t.Fatal("expected no parsed schedule for a past one-shot")
	}
	// Exactly now is not in the future either: approval would refuse at
	// RunAt, so the job could never run.
	if out := cronFastParse("hoje às 10h revisar", now); out.rejected != cronPastScheduleMessage {
		t.Errorf("at-now one-shot: rejected = %q, want %q", out.rejected, cronPastScheduleMessage)
	}
	// Tomorrow at an hour already passed today is still in the future.
	if out := cronFastParse("amanhã às 8h revisar", now); out.parsed == nil || out.rejected != "" {
		t.Errorf("amanhã às 8h: outcome = %+v, want parsed", out)
	}
}

func TestCronFastParse_FallsThroughOnUnknown(t *testing.T) {
	t.Parallel()

	now := time.Now()
	cases := []string{
		"agenda algum dia uma reunião",      // no time spec
		"me lembra que preciso comprar pão", // no time
		"agenda toda lua cheia jantar",      // not a real weekday
		"daqui 0 minutos checar",            // zero duration not useful
		"hoje às 9h",                        // no prompt
		"",
		"oi tudo bem",
	}
	for _, tc := range cases {
		if got := cronFastParse(tc, now); got.parsed != nil || got.rejected != "" {
			t.Errorf("expected zero outcome for %q, got %+v", tc, got)
		}
	}
}

func TestCronFastParse_StripsVerbPrefixes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	prefixes := []string{
		"agenda ", "agendar ", "agende ",
		"me lembra ", "me lembre ",
		"me lembra de ", "me lembre de ",
		"cria um lembrete ", "criar lembrete ",
	}
	for _, p := range prefixes {
		input := p + "todo dia às 9h checar"
		got := parseOrFatal(t, input, now)
		if got.Prompt != "checar" {
			t.Errorf("%q: prompt = %q, want %q", input, got.Prompt, "checar")
		}
	}
}

// TestCronFastParse_WhitespaceFidelity covers outer whitespace around the
// message: trailing spaces, newlines and NBSP must not shift the normalized
// copy (which would store a task missing its first rune), and leading
// whitespace must not prevent the verb prefix from being stripped.
func TestCronFastParse_WhitespaceFidelity(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	nfdCafe := "cafe" + "\u0301"
	cases := []struct {
		in   string
		want string
	}{
		{"todo dia às 9h revisar ", "revisar"},
		{"me lembra amanhã às 9h revisar emails\n", "revisar emails"},
		{"todo dia às 9h tomar água\u00A0", "tomar água"},
		{"  agenda todo dia às 9h checar", "checar"},
		{"\tme lembra amanhã às 15h de fazer deploy  ", "fazer deploy"},
		{"me lembra amanhã às 9h revisar " + nfdCafe + " ", "revisar " + nfdCafe},
		{"todo dia às 9h ÁGUA e 🔥 ligar", "ÁGUA e 🔥 ligar"},
	}
	for _, tc := range cases {
		got := parseOrFatal(t, tc.in, now)
		if got.Prompt != tc.want {
			t.Errorf("%q: prompt = %q, want %q", tc.in, got.Prompt, tc.want)
		}
	}
}

// TestCronFastParse_DropsNothingAfterTask confirms the fast path keeps the
// whole tail after the schedule: its task is a suffix of the matched clause,
// so no message content can be dropped silently.
func TestCronFastParse_DropsNothingAfterTask(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	got := parseOrFatal(t, "todo dia às 9h revisar emails e fazer deploy amanhã", now)
	if got.Prompt != "revisar emails e fazer deploy amanhã" {
		t.Fatalf("prompt = %q, want full tail preserved", got.Prompt)
	}
}
