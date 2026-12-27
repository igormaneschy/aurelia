package telegram

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// cronLLMAmbiguousMessage refuses a parse whose schedule is unusable: an
// explicit reject signal, a task that is not a literal word-bounded portion
// of the message, or a schedule the system's own parsers reject.
const cronLLMAmbiguousMessage = "Não entendi o agendamento; nada foi agendado. Tente reformular, ex.: \"agenda todo dia às 9h revisar emails\"."

// cronLLMMissingTaskMessage refuses a parse without a usable task, distinct
// from the ambiguous-schedule refusal.
const cronLLMMissingTaskMessage = "Não identifiquei a tarefa; nada foi agendado. Diga o que fazer, ex.: \"me lembra amanhã às 9h revisar emails\"."

// cronSchedulingVocab holds the normalized (lowercase, accent-stripped)
// vocabulary a scheduling message may carry around its task without adding
// content: command verbs, connectors, courtesy words, weekdays, months,
// periods and relative-time words. Clock shapes ("9h", "9h30") and bare
// numbers with time context are matched by cronMessageHoldsOnlyScheduling.
// "não", the avisar/marcar families, "antes"/"depois", "do" and bare
// numbers outside clock context are deliberately absent: dropping them
// means the extraction may be truncated.
var cronSchedulingVocab = map[string]bool{
	// command verbs. The avisar/marcar families are deliberately absent:
	// dropping them can truncate the task ("avisar o João" → "o João").
	"agendar": true, "agenda": true, "agende": true,
	"lembrar": true, "lembra": true, "lembre": true,
	"criar": true, "cria": true, "crie": true,
	// pronouns and courtesy
	"me": true, "mim": true,
	// obrigado/obrigada/valeu/favor/por/pode and the manha/tarde/noite
	// periods are deliberately absent: only the recognized full phrases
	// next to a time or as courtesy remain acceptable (cronCourtesyPhrases).
	// connectors and articles. "do" is deliberately absent: a dropped
	// "do dia"/"do mês" must flag the extraction for activation.
	"de": true, "da": true, "das": true, "dos": true,
	"para": true, "pra": true, "pro": true, "que": true, "e": true,
	"a": true, "o": true, "os": true, "as": true, "um": true, "uma": true,
	// periods and day parts
	"todo": true, "toda": true, "todos": true, "todas": true,
	"hoje": true, "amanha": true,
	"dia":   true, // "antes"/"depois" deliberately absent: time modifiers carry meaning
	"agora": true, "anteontem": true, "meio": true, "meia": true,
	"diariamente": true, "semanalmente": true, "mensalmente": true,
	// relative time
	"daqui": true, "em": true, "minuto": true, "minutos": true,
	"min": true, "mins": true, "hora": true, "horas": true,
	"cada": true, "semana": true, "semanas": true,
	"mes": true, "meses": true,
	"proximo": true, "proxima": true,
	// weekdays (singular and plural; "-feira" splits at tokenization)
	"domingo": true, "domingos": true,
	"segunda": true, "segundas": true,
	"terca": true, "tercas": true,
	"quarta": true, "quartas": true,
	"quinta": true, "quintas": true,
	"sexta": true, "sextas": true,
	"sabado": true, "sabados": true,
	"feira": true, "feiras": true,
	// months
	"janeiro": true, "fevereiro": true, "marco": true, "abril": true,
	"maio": true, "junho": true, "julho": true, "agosto": true,
	"setembro": true, "outubro": true, "novembro": true, "dezembro": true,
}

// validateCronLLMParse enforces the fidelity rules on an LLM-parsed
// schedule. Returns "" when creation can proceed (parsed.NeedsActivation
// then tells the caller whether the extraction may be incomplete), or the
// user-facing Portuguese message for the refusal:
//   - the LLM produced nothing usable or explicitly signalled reject;
//   - the task is empty or made only of scheduling words;
//   - the task is not a literal word-bounded portion of the message;
//   - the schedule itself is invalid (cron expression or run_at), checked
//     with the system's own parsers so no raw command error reaches the user.
//
// When the message holds content beyond the scheduling vocabulary (a dropped
// negation, a second clause), the parse is NOT refused — it is flagged via
// NeedsActivation so the job stays pending with Ativar instead of being
// auto-approved on a possibly truncated task.
func validateCronLLMParse(text string, parsed *cronCreateParsed, now time.Time, tzName string) string {
	if parsed == nil || parsed.Type == cronTypeReject {
		return cronLLMAmbiguousMessage
	}
	task := strings.TrimSpace(parsed.Prompt)
	if task == "" || cronMessageHoldsOnlyScheduling(task) {
		return cronLLMMissingTaskMessage
	}
	start, end, ok := cronFindAtWordBoundary(text, task)
	if !ok {
		return cronLLMAmbiguousMessage
	}
	switch parsed.Type {
	case "cron":
		if err := cron.ValidateCronExpr(parsed.CronExpr, now, tzName); err != nil {
			return cronLLMAmbiguousMessage
		}
	case "once":
		if _, err := time.Parse(time.RFC3339, parsed.RunAt); err != nil {
			return cronLLMAmbiguousMessage
		}
	}
	if !cronMessageHoldsOnlyScheduling(text[:start] + text[end:]) {
		parsed.NeedsActivation = true
	}
	return ""
}

// cronMessageHoldsOnlyScheduling reports whether every word of message is
// scheduling vocabulary: a command verb, connector, weekday, month, period,
// courtesy word, a clock shape ("9h", "9h30"), or a bare number with time
// context. Any other word — including "não", a bare year like "2026" and a
// dropped "do dia" — means the message carries content a parse may have
// dropped.
func cronMessageHoldsOnlyScheduling(message string) bool {
	words := cronWords(message)
	normalized := make([]string, len(words))
	for i, w := range words {
		normalized[i] = normalizeCronWord(w)
	}
	for i := 0; i < len(normalized); {
		w := normalized[i]
		if i+1 < len(normalized) && cronCourtesyPhrases[w][normalized[i+1]] {
			i += 2
			continue
		}
		if cronSchedulingVocab[w] || cronIsClockShape(w) {
			i++
			continue
		}
		if cronIsBareNumber(w) && cronNumberHasTimeContext(normalized, i) {
			i++
			continue
		}
		return false
	}
	return true
}

// cronCourtesyPhrases are the multi-word courtesies and parts-of-day that
// stay acceptable only as the recognized full phrase ("por favor",
// "da manhã"). Their words alone carry meaning and must flag the parse.
var cronCourtesyPhrases = map[string]map[string]bool{
	"por": {"favor": true},
	"da":  {"manha": true, "tarde": true, "noite": true},
}

// cronIsClockShape matches clock tokens: digits and 'h' only, with at
// least one of each ("9h", "9h30").
func cronIsClockShape(word string) bool {
	digits, hs := false, false
	for _, r := range word {
		if unicode.IsDigit(r) {
			digits = true
		} else if r == 'h' {
			hs = true
		} else {
			return false
		}
	}
	return digits && hs
}

// cronIsBareNumber reports whether the word is only digits ("2", "2026",
// or the two halves of a colon-split clock like "09" and "30").
func cronIsBareNumber(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// cronNumberHasTimeContext reports whether the bare number at index i sits
// next to time/date vocabulary — within two words, so "5 de janeiro"
// qualifies — or next to another bare number, the halves of a colon-split
// clock ("09 30").
func cronNumberHasTimeContext(words []string, i int) bool {
	for j := i - 2; j <= i+2; j++ {
		if j < 0 || j >= len(words) || j == i {
			continue
		}
		if cronTimeDateWords[words[j]] {
			return true
		}
		if (j == i-1 || j == i+1) && cronIsBareNumber(words[j]) {
			return true
		}
	}
	return false
}

// cronTimeDateWords are the time/date vocabulary words that give a bare
// number scheduling context ("2 horas", "dia 5", "5 de janeiro").
var cronTimeDateWords = map[string]bool{
	"hora": true, "horas": true, "minuto": true, "minutos": true,
	"min": true, "mins": true, "dia": true, "mes": true,
	"semana": true, "semanas": true, "hoje": true, "amanha": true,
	"anteontem": true, "agora": true, "meio": true, "meia": true,
	"domingo": true, "domingos": true, "segunda": true, "segundas": true,
	"terca": true, "tercas": true, "quarta": true, "quartas": true,
	"quinta": true, "quintas": true, "sexta": true, "sextas": true,
	"sabado": true, "sabados": true, "feira": true, "feiras": true,
	"janeiro": true, "fevereiro": true, "marco": true, "abril": true,
	"maio": true, "junho": true, "julho": true, "agosto": true,
	"setembro": true, "outubro": true, "novembro": true, "dezembro": true,
}

// normalizeCronWord lowercases, strips accents and drops combining marks so
// vocabulary matching survives case and NFC/NFD input.
func normalizeCronWord(word string) string {
	var b strings.Builder
	for _, r := range word {
		if !unicode.In(r, unicode.Mn, unicode.Me) {
			b.WriteRune(r)
		}
	}
	return stripAccents(strings.ToLower(b.String()))
}

// cronWords splits message into word tokens on runs of characters that are
// neither letters nor digits (Unicode-aware), so punctuation and spacing
// never produce empty words.
func cronWords(message string) []string {
	var words []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			words = append(words, current.String())
			current.Reset()
		}
	}
	for _, r := range message {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return words
}

// cronFindAtWordBoundary locates task in text as whole words: the runes on
// both sides, when present, must not be letters or digits. A partial-word
// match (e.g. "evisar" inside "revisar") is not a literal portion.
func cronFindAtWordBoundary(text, task string) (start, end int, ok bool) {
	if task == "" {
		return 0, 0, false
	}
	for offset := 0; offset <= len(text)-len(task); {
		i := strings.Index(text[offset:], task)
		if i < 0 {
			return 0, 0, false
		}
		start = offset + i
		end = start + len(task)
		if !cronEdgeIsWord(text, start, true) && !cronEdgeIsWord(text, end, false) {
			return start, end, true
		}
		offset = start + 1
	}
	return 0, 0, false
}

// cronEdgeIsWord reports whether the rune adjacent to pos is a word
// character (letter or digit): the rune before pos when left, the rune at
// pos otherwise. String edges are not word characters.
func cronEdgeIsWord(text string, pos int, left bool) bool {
	if left {
		if pos == 0 {
			return false
		}
		r, _ := utf8.DecodeLastRuneInString(text[:pos])
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	if pos >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[pos:])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
