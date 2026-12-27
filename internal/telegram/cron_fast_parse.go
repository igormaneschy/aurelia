package telegram

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// cronParseOutcome is the result of cronFastParse. Exactly one of the two
// fields is set, or neither:
//   - parsed: a usable schedule whose Prompt is the user's literal task text;
//   - rejected: a user-facing Portuguese message for a recognized pattern
//     with an unusable schedule (invalid or past). The caller must NOT fall
//     back to the LLM for rejections — guessing is exactly what the spec
//     forbids ("Creation requires a parseable, unambiguous, future
//     schedule").
type cronParseOutcome struct {
	parsed   *cronCreateParsed
	rejected string
}

// cronMatch is a recognized scheduling pattern: the parsed schedule with an
// empty Prompt, the byte range of the task within the match text, or a
// rejection for a schedule the pattern recognized but cannot use.
type cronMatch struct {
	parsed      *cronCreateParsed
	promptStart int
	promptEnd   int
	reject      string
}

const (
	cronInvalidTimeMessage  = "Não entendi o horário. Use horas válidas, ex.: \"me lembra amanhã às 9h revisar emails\"."
	cronPastScheduleMessage = "Esse horário já passou; nada foi agendado. Ex.: \"me lembra amanhã às 9h revisar emails\"."
)

// cronFastParse extracts scheduling parameters from common phrasings without
// an LLM round-trip. Returns the zero outcome when the message doesn't fit
// any supported pattern — the caller falls back to the LLM parser.
//
// Supported (Portuguese, accent- and case-insensitive):
//   - daily:    "todo dia às Nh[MM] PROMPT" / "diariamente às Nh[MM] PROMPT"
//   - weekly:   "toda <weekday> às Nh[MM] PROMPT" (incl. "toda segunda-feira")
//   - tomorrow: "amanha às Nh[MM] PROMPT"
//   - today:    "hoje às Nh[MM] PROMPT"
//   - relative: "daqui [a] N min[utos]|h[oras] PROMPT" / "em N horas PROMPT"
//
// `now` is injected so tests can pin time; production callers pass a
// location-aware now so "hoje"/"amanhã" use the user's local day.
func cronFastParse(text string, now time.Time) cronParseOutcome {
	// Trim once, before the map is built: trailing whitespace would shift
	// the normalized copy's offsets (storing a task missing its first
	// rune), and leading whitespace would hide the verb prefix.
	m := newCronTextMap(strings.TrimSpace(text))
	s := m.match
	if s == "" {
		return cronParseOutcome{}
	}
	attempts := []func(string) (cronMatch, bool){
		matchDaily,
		matchWeekly,
		func(s string) (cronMatch, bool) { return matchDay(s, "amanha", now.AddDate(0, 0, 1), now) },
		func(s string) (cronMatch, bool) { return matchDay(s, "hoje", now, now) },
		func(s string) (cronMatch, bool) { return matchRelative(s, now) },
	}
	for _, attempt := range attempts {
		match, ok := attempt(s)
		if !ok {
			continue
		}
		// The task is sliced from the user's ORIGINAL text, not the
		// normalized copy: accents, case and punctuation survive (design
		// decision 7, "Stored prompts preserve user fidelity").
		prompt := m.sliceOriginal(match.promptStart, match.promptEnd)
		if prompt == "" {
			continue // no task: nothing to schedule, try the next pattern, then the LLM
		}
		if match.reject != "" {
			return cronParseOutcome{rejected: match.reject}
		}
		match.parsed.Prompt = prompt
		return cronParseOutcome{parsed: match.parsed}
	}
	return cronParseOutcome{}
}

// cronVerbPrefixes are the command verb prefixes removed before matching.
// Order matters: longer prefixes first so "cria um lembrete de " is stripped
// before "cria um lembrete ".
var cronVerbPrefixes = []string{
	"me lembre de ", "me lembre que ", "me lembre ",
	"me lembra de ", "me lembra que ", "me lembra ",
	"cria um lembrete de ", "cria um lembrete que ", "cria um lembrete ",
	"crie um lembrete de ", "crie um lembrete que ", "crie um lembrete ",
	"criar lembrete de ", "criar lembrete que ", "criar lembrete ",
	"cria um agendamento de ", "cria um agendamento que ", "cria um agendamento ",
	"crie um agendamento de ", "crie um agendamento que ", "crie um agendamento ",
	"criar agendamento de ", "criar agendamento que ", "criar agendamento ",
	"agendar ", "agende ", "agenda ",
}

// cronTextMap is a normalized copy of a message plus the mapping back to the
// original text, so pattern matching is accent- and case-insensitive while
// the stored task keeps the user's literal text (design decision 7). The
// normalization lowercases each rune, drops combining marks (NFD accents),
// strips known precomposed accents, and removes the verb prefix. Deletions
// (dropped marks) and expansions (a rune lowercasing to several) are tracked
// per rune so sliceOriginal maps match offsets back exactly.
type cronTextMap struct {
	match       string // normalized copy used for matching (prefix stripped, trimmed)
	matchOffset int    // byte offset of match within the full normalized string
	orig        []rune // the original message's runes
	offsets     []int  // offsets[n] = byte offset of normalized rune n within the normalized string
	origIdx     []int  // origIdx[n] = index in orig of the rune producing normalized rune n
}

func newCronTextMap(text string) cronTextMap {
	orig := []rune(text)
	var norm strings.Builder
	var offsets, origIdx []int
	for i := 0; i < len(orig); i++ {
		r := orig[i]
		if unicode.In(r, unicode.Mn, unicode.Me) {
			continue // combining mark (NFD input): no matchable character, stays in orig
		}
		// Lowercase, then strip known accents, as the legacy pipeline did.
		// A replacement can change the rune count, so every produced rune
		// maps back to the single original rune that caused it.
		for _, sr := range accentReplacer.Replace(string(unicode.ToLower(r))) {
			offsets = append(offsets, norm.Len())
			origIdx = append(origIdx, i)
			norm.WriteRune(sr)
		}
	}
	normStr := norm.String()

	rest := normStr
	for _, p := range cronVerbPrefixes {
		if strings.HasPrefix(rest, p) {
			rest = rest[len(p):]
			break
		}
	}
	// The caller trimmed the message, so only leading whitespace can remain
	// (e.g. a double space after the verb prefix); a trailing trim here
	// would be a no-op at best and an offset corruption at worst.
	trimmed := strings.TrimLeftFunc(rest, unicode.IsSpace)
	// matchOffset: bytes of normStr consumed before the matchable text
	// (verb prefix + any leading whitespace).
	matchOffset := len(normStr) - len(rest) + (len(rest) - len(trimmed))
	return cronTextMap{
		match:       trimmed,
		matchOffset: matchOffset,
		orig:        orig,
		offsets:     offsets,
		origIdx:     origIdx,
	}
}

// runeIndexAt returns the index of the first normalized rune whose byte
// offset is >= byteOffset (len(offsets) when the offset is past the end).
func (m cronTextMap) runeIndexAt(byteOffset int) int {
	for i, off := range m.offsets {
		if off >= byteOffset {
			return i
		}
	}
	return len(m.offsets)
}

// sliceOriginal returns the original-text region corresponding to the match
// text byte range [start, end), extended over combining marks attached to
// its last rune, with outer whitespace trimmed. The result is the user's
// literal task text.
func (m cronTextMap) sliceOriginal(start, end int) string {
	if end <= start || len(m.origIdx) == 0 {
		return ""
	}
	first := m.runeIndexAt(m.matchOffset + start)
	last := m.runeIndexAt(m.matchOffset+end) - 1
	if first >= len(m.origIdx) || last < first {
		return ""
	}
	origStart := m.origIdx[first]
	origEnd := m.origIdx[last] + 1
	// In NFD a combining mark follows its base rune; extend over marks so
	// the stored task keeps the character the user actually typed.
	for origEnd < len(m.orig) && unicode.In(m.orig[origEnd], unicode.Mn, unicode.Me) {
		origEnd++
	}
	return strings.TrimSpace(string(m.orig[origStart:origEnd]))
}

var (
	dailyPrefix    = regexp.MustCompile(`^(?:todo\s+dia|todos\s+os\s+dias|diariamente)\s+`)
	weeklyPrefix   = regexp.MustCompile(`^(?:toda(?:s\s+as)?)\s+([a-z-]+)\s+`)
	relativePrefix = regexp.MustCompile(`^(?:daqui(?:\s+a)?|em)\s+(\d{1,3})\s+(minutos?|mins?|horas?|hora|h)\b\s*`)
	timeSpecRE     = regexp.MustCompile(`^(?:as\s+)?(\d{1,2})(?:h(\d{0,2})?|:(\d{1,2})|\s+horas?)\s*`)
)

// weekdays maps Portuguese weekday names (accent-stripped, singular) to time.Weekday.
// Plural forms ("segundas") and "-feira" suffix are handled by matchWeekday.
var weekdays = map[string]time.Weekday{
	"domingo": time.Sunday,
	"segunda": time.Monday,
	"terca":   time.Tuesday,
	"quarta":  time.Wednesday,
	"quinta":  time.Thursday,
	"sexta":   time.Friday,
	"sabado":  time.Saturday,
}

func matchWeekday(w string) (time.Weekday, bool) {
	w = strings.TrimSuffix(w, "-feira")
	w = strings.TrimSuffix(w, "s") // "segundas" → "segunda"
	wd, ok := weekdays[w]
	return wd, ok
}

// cronClause pairs a parsed schedule with the task byte range (offsets
// relative to base) and turns an invalid time spec into a rejection carrying
// the same range, so the day and weekly matchers share the found/valid/
// reject plumbing.
func cronClause(base int, spec cronTimeSpec, parsed *cronCreateParsed) cronMatch {
	match := cronMatch{
		parsed:      parsed,
		promptStart: base + spec.taskStart,
		promptEnd:   base + spec.taskEnd,
	}
	if !spec.valid {
		match.parsed = nil
		match.reject = cronInvalidTimeMessage
	}
	return match
}

func matchDaily(s string) (cronMatch, bool) {
	loc := dailyPrefix.FindStringIndex(s)
	if loc == nil {
		return cronMatch{}, false
	}
	base := loc[1]
	spec := parseTimeSpec(s[base:])
	if !spec.found {
		return cronMatch{}, false
	}
	return cronClause(base, spec, &cronCreateParsed{
		Type:     "cron",
		CronExpr: fmt.Sprintf("%d %d * * *", spec.minute, spec.hour),
	}), true
}

func matchWeekly(s string) (cronMatch, bool) {
	m := weeklyPrefix.FindStringSubmatchIndex(s)
	if m == nil {
		return cronMatch{}, false
	}
	wd, ok := matchWeekday(s[m[2]:m[3]])
	if !ok {
		return cronMatch{}, false
	}
	spec := parseTimeSpec(s[m[1]:])
	if !spec.found {
		return cronMatch{}, false
	}
	return cronClause(m[1], spec, &cronCreateParsed{
		Type:     "cron",
		CronExpr: fmt.Sprintf("%d %d * * %d", spec.minute, spec.hour, int(wd)),
	}), true
}

// matchDay handles "amanha ..." / "hoje ..." — baseDate provides the date,
// the parsed time spec provides the wall clock. A one-shot whose run time
// is not after now is rejected instead of creating a dead job: approval
// already refuses at and after RunAt (ErrOneShotRunAtReached), so a past
// schedule could never run.
func matchDay(s, marker string, baseDate, now time.Time) (cronMatch, bool) {
	if !strings.HasPrefix(s, marker+" ") && s != marker {
		return cronMatch{}, false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(s, marker))
	base := len(s) - len(rest)
	spec := parseTimeSpec(rest)
	if !spec.found {
		return cronMatch{}, false
	}
	runAt := time.Date(baseDate.Year(), baseDate.Month(), baseDate.Day(),
		spec.hour, spec.minute, 0, 0, baseDate.Location())
	match := cronClause(base, spec, &cronCreateParsed{
		Type:  "once",
		RunAt: runAt.Format(time.RFC3339),
	})
	if spec.valid && !runAt.After(now) {
		match.reject = cronPastScheduleMessage
	}
	return match, true
}

func matchRelative(s string, now time.Time) (cronMatch, bool) {
	m := relativePrefix.FindStringSubmatch(s)
	if m == nil {
		return cronMatch{}, false
	}
	// relativePrefix guarantees digits, so Atoi cannot fail.
	n, _ := strconv.Atoi(m[1])
	if n <= 0 {
		return cronMatch{}, false
	}
	unit := m[2]
	var dur time.Duration
	switch {
	case strings.HasPrefix(unit, "min"):
		dur = time.Duration(n) * time.Minute
	case strings.HasPrefix(unit, "hora") || unit == "h":
		dur = time.Duration(n) * time.Hour
	default:
		return cronMatch{}, false
	}
	// The prompt is always a suffix of s (filler stripping and trimming only
	// remove from the front/end), so its byte range is derivable from length.
	prompt := stripCronFiller(strings.TrimSpace(s[len(m[0]):]))
	if prompt == "" {
		return cronMatch{}, false
	}
	return cronMatch{
		parsed: &cronCreateParsed{
			Type:  "once",
			RunAt: now.Add(dur).Format(time.RFC3339),
		},
		promptStart: len(s) - len(prompt),
		promptEnd:   len(s),
	}, true
}

// cronTimeSpec is the parsed time spec at the start of a scheduling clause.
type cronTimeSpec struct {
	found     bool // a time-shaped spec was present
	valid     bool // the spec is usable (hours/minutes in range)
	hour      int
	minute    int
	taskStart int // task byte range within parseTimeSpec's input
	taskEnd   int
}

// parseTimeSpec reads the time spec at the start of rest and locates the task
// text that follows it (after connector filler). found=false means no
// time-shaped spec — the caller may fall back to the LLM. found && !valid
// means the user asked for an impossible time and the caller must reject
// instead of guessing.
func parseTimeSpec(rest string) cronTimeSpec {
	rest = strings.TrimSpace(rest)
	m := timeSpecRE.FindStringSubmatch(rest)
	if m == nil {
		return cronTimeSpec{}
	}
	spec := cronTimeSpec{found: true}
	// The task range is computed even for invalid times so callers can tell
	// "impossible time without a task" (fall through) from "impossible time
	// with a task" (reject). The task is always a suffix of rest (filler
	// stripping and trimming only remove from the front/end).
	body := stripCronFiller(strings.TrimSpace(rest[len(m[0]):]))
	spec.taskStart = len(rest) - len(body)
	spec.taskEnd = len(rest)
	// timeSpecRE guarantees 1-2 digits, so Atoi cannot fail.
	hour, _ := strconv.Atoi(m[1])
	minute := 0
	if m[2] != "" {
		minute, _ = strconv.Atoi(m[2])
	} else if m[3] != "" {
		minute, _ = strconv.Atoi(m[3])
	}
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return spec
	}
	spec.valid = true
	spec.hour = hour
	spec.minute = minute
	return spec
}

// stripCronFiller drops connector words that often appear between the time
// spec and the actual action — "às 9h **de** revisar emails". The task body
// is always a suffix of its source, so callers derive the task's byte offset
// as len(source) - len(task).
func stripCronFiller(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"de ", "para ", "pra ", "que "} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSpace(s[len(p):])
		}
	}
	return s
}
