package telegram

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// cronScheduleText is a parsed schedule in the shape confirmations and cards
// carry it: either a recurring cron expression or a one-shot RFC3339 instant.
type cronScheduleText struct {
	Type     string // "cron" or "once"
	CronExpr string
	RunAt    string // RFC3339
}

const (
	cronScheduleFallbackRecurring = "agendamento recorrente (horário personalizado)"
	cronScheduleFallbackOnce      = "agendamento pontual (horário personalizado)"
)

// ptWeekdayNames indexes cron weekday numbers (0 = Sunday, 7 also Sunday).
var ptWeekdayNames = [7]string{
	"domingo", "segunda-feira", "terça-feira", "quarta-feira",
	"quinta-feira", "sexta-feira", "sábado",
}

// formatCronSchedulePT renders a schedule as a short Portuguese phrase for
// user-facing messages (design decision 4: next run described in the user's
// profile timezone, never as a raw cron expression). Patterns it cannot map
// confidently fall back to a generic label — showing raw cron in the main
// message is not an option. now and loc make the one-shot "hoje"/"amanhã"
// wording location-aware; a nil loc means UTC.
func formatCronSchedulePT(s cronScheduleText, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	switch s.Type {
	case "once":
		return formatOnceSchedulePT(s.RunAt, now, loc)
	case "cron":
		return formatRecurringSchedulePT(s.CronExpr)
	default:
		return cronScheduleFallbackRecurring
	}
}

// formatOnceSchedulePT words a one-shot relative to the user's local day:
// "hoje às 15:00", "amanhã às 09:00", or an explicit date.
func formatOnceSchedulePT(runAt string, now time.Time, loc *time.Location) string {
	t, err := time.Parse(time.RFC3339, runAt)
	if err != nil {
		return cronScheduleFallbackOnce
	}
	t = t.In(loc)
	nowL := now.In(loc)
	const clock = "15:04"
	switch {
	case sameCalendarDay(t, nowL):
		return "hoje às " + t.Format(clock)
	case sameCalendarDay(t, nowL.AddDate(0, 0, 1)):
		return "amanhã às " + t.Format(clock)
	case t.Year() == nowL.Year():
		return t.Format("02/01") + " às " + t.Format(clock)
	default:
		return t.Format("02/01/2006") + " às " + t.Format(clock)
	}
}

func sameCalendarDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// formatRecurringSchedulePT maps the common cron shapes to Portuguese prose:
// every N minutes/hours, daily, fixed weekday(s)/weekday range, or a monthly
// day. Anything else falls back to the generic label.
func formatRecurringSchedulePT(expr string) string {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return cronScheduleFallbackRecurring
	}
	var f [5]string
	copy(f[:], fields)
	matchers := []func([5]string) (string, bool){
		cronEveryMinutesPT,
		cronEveryHoursPT,
		cronDailyOrWeekdayPT,
	}
	for _, match := range matchers {
		if phrase, ok := match(f); ok {
			return phrase
		}
	}
	return cronScheduleFallbackRecurring
}

// cronEveryMinutesPT matches "*/N * * * *" with N >= 2.
func cronEveryMinutesPT(f [5]string) (string, bool) {
	n, ok := cronStepValue(f[0])
	if !ok || n < 2 || f[1] != "*" || f[2] != "*" || f[3] != "*" || f[4] != "*" {
		return "", false
	}
	return fmt.Sprintf("a cada %d minutos", n), true
}

// cronEveryHoursPT matches "M */N * * *" with N >= 2 and a fixed minute.
func cronEveryHoursPT(f [5]string) (string, bool) {
	n, ok := cronStepValue(f[1])
	if !ok || n < 2 || f[2] != "*" || f[3] != "*" || f[4] != "*" {
		return "", false
	}
	minute, err := strconv.Atoi(f[0])
	if err != nil || minute < 0 || minute > 59 {
		return "", false
	}
	if minute == 0 {
		return fmt.Sprintf("a cada %d horas", n), true
	}
	return fmt.Sprintf("a cada %d horas, no minuto %02d", n, minute), true
}

// cronDailyOrWeekdayPT matches fixed-time schedules: daily ("* * *"), a
// monthly day, or a weekday list/range.
func cronDailyOrWeekdayPT(f [5]string) (string, bool) {
	minute, hour, ok := cronFixedTime(f[0], f[1])
	if !ok {
		return "", false
	}
	clock := fmt.Sprintf("%02d:%02d", hour, minute)
	switch {
	case f[2] == "*" && f[3] == "*" && f[4] == "*":
		return "todos os dias às " + clock, true
	case f[2] != "*" && f[3] == "*" && f[4] == "*":
		day, err := strconv.Atoi(f[2])
		if err != nil || day < 1 || day > 31 {
			return "", false
		}
		return fmt.Sprintf("todo dia %d do mês às %s", day, clock), true
	case f[2] == "*" && f[3] == "*" && f[4] != "*":
		where, ok := cronWeekdayPhrase(f[4])
		if !ok {
			return "", false
		}
		return where + " às " + clock, true
	}
	return "", false
}

// cronStepValue parses a "*/N" step field; ok=false for anything else.
func cronStepValue(field string) (int, bool) {
	if !strings.HasPrefix(field, "*/") {
		return 0, false
	}
	n, err := strconv.Atoi(field[2:])
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

// cronFixedTime parses plain minute/hour fields within range.
func cronFixedTime(minuteF, hourF string) (minute, hour int, ok bool) {
	minute, err1 := strconv.Atoi(minuteF)
	hour, err2 := strconv.Atoi(hourF)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if minute < 0 || minute > 59 || hour < 0 || hour > 23 {
		return 0, 0, false
	}
	return minute, hour, true
}

// cronWeekdayPhrase renders a cron weekday field as Portuguese prose:
// "1,3" → "toda segunda-feira e quarta-feira", "1-5" → "de segunda-feira a
// sexta-feira", a single value → "toda <name>". Mixed lists/ranges or invalid
// numbers fall back.
func cronWeekdayPhrase(field string) (string, bool) {
	parts := strings.Split(field, ",")
	if len(parts) == 1 {
		if i := strings.Index(parts[0], "-"); i >= 0 {
			lo, hi := parts[0][:i], parts[0][i+1:]
			if cronIsWholeWeekRange(lo, hi) {
				return "todos os dias", true
			}
			a, errA := cronWeekdayNumber(lo)
			b, errB := cronWeekdayNumber(hi)
			if errA != nil || errB != nil {
				return "", false
			}
			if a > b {
				return "", false // reversed range: generic fallback
			}
			return fmt.Sprintf("de %s a %s", ptWeekdayNames[a], ptWeekdayNames[b]), true
		}
	}
	var names []string
	for _, p := range parts {
		if strings.Contains(p, "-") {
			return "", false // mixed ranges and lists fall back
		}
		w, err := cronWeekdayNumber(p)
		if err != nil {
			return "", false
		}
		names = append(names, ptWeekdayNames[w])
	}
	switch len(names) {
	case 1:
		return "toda " + names[0], true
	case 2:
		return "toda " + names[0] + " e " + names[1], true
	default:
		return "toda " + strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1], true
	}
}

// cronIsWholeWeekRange reports whether a raw "lo-hi" weekday range covers
// every day (0-6, 0-7 or 1-7). Checked on raw numbers: cronWeekdayNumber
// maps 7 to Sunday, which would collapse "0-7" into "0-0".
func cronIsWholeWeekRange(lo, hi string) bool {
	loN, err := strconv.Atoi(lo)
	if err != nil {
		return false
	}
	hiN, err := strconv.Atoi(hi)
	if err != nil {
		return false
	}
	return (loN == 0 && (hiN == 6 || hiN == 7)) || (loN == 1 && hiN == 7)
}

// cronWeekdayNumber converts a cron weekday token to an index in
// ptWeekdayNames; 7 is accepted as Sunday.
func cronWeekdayNumber(token string) (int, error) {
	n, err := strconv.Atoi(token)
	if err != nil {
		return 0, err
	}
	switch {
	case n >= 0 && n <= 6:
		return n, nil
	case n == 7:
		return 0, nil
	default:
		return 0, fmt.Errorf("weekday out of range: %d", n)
	}
}
