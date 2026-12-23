package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/cron"
)

func (bc *BotController) cmdCronList(chatID int64, threadID int, userID int64) (string, error) {
	if bc.cronHandler == nil {
		return "Sistema de agendamentos não disponível.", nil
	}
	ctx := context.Background()
	userIDStr := fmt.Sprintf("%d", userID)
	jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, userIDStr)
	if err != nil {
		return "", fmt.Errorf("falha ao listar agendamentos: %w", err)
	}
	// Filter by current chat and thread so jobs from other groups/topics
	// or different threads are not exposed.
	var filtered []cron.CronJob
	for _, j := range jobs {
		if j.TargetChatID == chatID && j.TargetThreadID == threadID {
			filtered = append(filtered, j)
		}
	}
	if len(filtered) == 0 {
		return "Nenhum agendamento encontrado neste chat.", nil
	}
	return formatCronJobs(filtered), nil
}

func (bc *BotController) cmdCronCancel(chatID int64, threadID int, userID int64, text string) (string, error) {
	if bc.cronHandler == nil {
		return "Sistema de agendamentos não disponível.", nil
	}

	jobID := extractLastWord(text)
	if jobID == "" || !looksLikeJobID(jobID) {
		return "Não encontrei o ID do agendamento na sua mensagem. Use 'meus agendamentos' pra ver a lista com os IDs.", nil
	}

	ctx := context.Background()
	userIDStr := fmt.Sprintf("%d", userID)

	// Verify the job belongs to this owner + current chat + thread before deletion.
	// Fetch owner's jobs and find the matching ID that is in this chat+thread.
	ownerJobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, userIDStr)
	if err != nil {
		return "", fmt.Errorf("falha ao buscar agendamentos: %w", err)
	}
	var match *cron.CronJob
	for _, j := range ownerJobs {
		if (j.ID == jobID || strings.HasPrefix(j.ID, jobID)) && j.TargetChatID == chatID && j.TargetThreadID == threadID {
			match = &j
			break
		}
	}
	if match == nil {
		return fmt.Sprintf("Nenhum agendamento com ID `%s` foi encontrado neste chat.", jobID), nil
	}

	if err := bc.cronHandler.service.DeleteJobByOwner(ctx, userIDStr, match.ID); err != nil {
		if errMsg := err.Error(); strings.Contains(strings.ToLower(errMsg), "not found") {
			return fmt.Sprintf("Nenhum agendamento com ID `%s` foi encontrado.", jobID), nil
		}
		return "", fmt.Errorf("falha ao cancelar agendamento: %w", err)
	}

	return fmt.Sprintf("Agendamento `%s` removido.", jobID), nil
}

// extractLastWord returns the last whitespace-separated token from text.
func extractLastWord(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

// looksLikeJobID checks if a string looks like a UUID prefix (alphanumeric, 4+ chars).
func looksLikeJobID(s string) bool {
	if len(s) < 4 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'f') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

const cronParseTimeout = 10 * time.Second

// cronCreateParsed holds the extracted scheduling parameters from LLM response.
type cronCreateParsed struct {
	Type     string `json:"type"`
	CronExpr string `json:"cron_expr,omitempty"`
	RunAt    string `json:"run_at,omitempty"`
	Prompt   string `json:"prompt"`

	// NeedsActivation marks a parse whose message held content beyond the
	// scheduling vocabulary (a dropped negation, a second clause): the task
	// may be incomplete, so the job must stay pending with Ativar and never
	// be auto-approved. Set only by validateCronLLMParse; never accepted
	// from LLM JSON.
	NeedsActivation bool `json:"-"`
}

// cronTypeReject is the LLM's explicit signal that a schedule is ambiguous,
// unparseable or in the past: the system creates no job and asks the user
// to rephrase.
const cronTypeReject = "reject"

// fenceRe strips markdown code fences (with optional "json" language tag)
// from LLM responses before JSON parsing.
var fenceRe = regexp.MustCompile("(?s)^```(?:json)?\\s*(.+?)\\s*```$")

// parseCronCreateResponse extracts JSON from the LLM response, tolerating markdown fences.
func parseCronCreateResponse(raw string) (*cronCreateParsed, error) {
	// Strip markdown code fences if present
	cleaned := strings.TrimSpace(raw)
	if m := fenceRe.FindStringSubmatch(cleaned); m != nil {
		cleaned = strings.TrimSpace(m[1])
	}

	var parsed cronCreateParsed
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil, fmt.Errorf("JSON parse error: %w", err)
	}

	// An explicit refusal (ambiguous, unparseable or past schedule) is a
	// valid response shape, not a parse error; validateCronLLMParse turns
	// it into the rephrase request.
	if parsed.Type == cronTypeReject {
		return &parsed, nil
	}

	if parsed.Prompt == "" {
		return nil, fmt.Errorf("missing prompt in response")
	}

	switch parsed.Type {
	case "cron":
		if parsed.CronExpr == "" {
			return nil, fmt.Errorf("missing cron_expr for cron type")
		}
	case "once":
		if parsed.RunAt == "" {
			return nil, fmt.Errorf("missing run_at for once type")
		}
	default:
		return nil, fmt.Errorf("unknown type %q", parsed.Type)
	}

	return &parsed, nil
}

func (bc *BotController) cmdCronCreate(c telebot.Context, text string) (string, error) {
	if bc.cronHandler == nil {
		return "Sistema de agendamentos não disponível.", nil
	}

	userID := safeSenderID(c.Sender())
	tzName, loc := bc.userTimezone(userID)
	now := time.Now().In(loc)

	// Fast path: try local regex parser before paying the LLM round-trip.
	// Pass location-aware now so "tomorrow" and "today" use user-local days.
	outcome := cronFastParse(text, now)
	if outcome.rejected != "" {
		// A recognized pattern with an unusable schedule (invalid or past):
		// never fall back to the LLM and guess — the spec requires asking
		// the user to rephrase instead.
		return outcome.rejected, nil
	}
	parsed := outcome.parsed
	if parsed == nil {
		if bc.bridge == nil {
			return "Processador não disponível para interpretar o agendamento.", nil
		}
		llmParsed, err := bc.parseCronWithLLM(text, now, displayTimezoneName(tzName))
		if err != nil {
			return "Não consegui interpretar o agendamento. Tente algo como: \"agenda todo dia às 9h revisar emails\"", nil
		}
		if msg := validateCronLLMParse(text, llmParsed, now, tzName); msg != "" {
			return msg, nil
		}
		parsed = llmParsed
	} else {
		log.Printf("command: cron_create fast-path matched (type=%s)", parsed.Type)
	}

	// DefaultCWD fallback applies only in private chats (no topic).
	// In groups / supergroups / topics the user must set /cwd explicitly —
	// DefaultCWD is a per-user convenience, not a shared project context.
	isPrivateChat := c.Chat().Type == telebot.ChatPrivate
	cwd := bc.currentCwdForContext(c.Chat().ID, c.Message().ThreadID, userID, isPrivateChat)

	return bc.createCronJob(c, parsed, userID, cwd, tzName)
}

// createCronJob persists the parsed schedule (recurring or once) and renders
// the confirmation reply.
func (bc *BotController) createCronJob(c telebot.Context, parsed *cronCreateParsed, userID int64, cwd string, tzName string) (string, error) {
	ctx := context.Background()
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userIDStr := fmt.Sprintf("%d", userID)

	var (
		jobID string
		err   error
	)
	switch parsed.Type {
	case "cron":
		jobID, err = bc.cronHandler.service.AddRecurringJob(ctx, userIDStr, chatID, threadID, parsed.CronExpr, parsed.Prompt, cwd, tzName, cron.CapabilityGrant{})
	case "once":
		jobID, err = bc.cronHandler.service.AddOnceJob(ctx, userIDStr, chatID, threadID, parsed.RunAt, parsed.Prompt, cwd, cron.CapabilityGrant{})
	default:
		return "Não consegui determinar o tipo de agendamento.", nil
	}

	if err != nil {
		if errors.Is(err, cron.ErrOneShotRunAtInPast) {
			// Defense in depth: the parsers reject past one-shots, but an
			// LLM-produced run_at that slipped through must not create a
			// dead job either.
			return cronPastScheduleMessage, nil
		}
		return "", fmt.Errorf("falha ao criar agendamento: %w", err)
	}

	switch parsed.Type {
	case "cron":
		return fmt.Sprintf("Agendamento recorrente criado (`%s`)\nSchedule: `%s`\nPrompt: %s\nRevise em conversa privada: /cron review %s", jobID, parsed.CronExpr, parsed.Prompt, jobID), nil
	default:
		return fmt.Sprintf("Agendamento pontual criado (`%s`)\nQuando: %s\nPrompt: %s\nRevise em conversa privada: /cron review %s", jobID, parsed.RunAt, parsed.Prompt, jobID), nil
	}
}

// --- Timezone-aware cron parsing ---

// cronParseSystemPromptForLocation builds the LLM cron parse prompt with
// location-aware timezone guidance instead of the old hardcoded BRT.
func cronParseSystemPromptForLocation(now time.Time, tzName string) string {
	_, offset := now.Zone()
	offsetText := formatUTCOffset(offset)
	if tzName == "" {
		tzName = "UTC"
	}
	return fmt.Sprintf(`You are a scheduling assistant. Extract scheduling parameters from the user's message.

Respond with ONLY a JSON object (no markdown, no explanation):

For recurring schedules:
{"type":"cron","cron_expr":"<cron expression>","prompt":"<what to do>"}

For one-time schedules:
{"type":"once","run_at":"<ISO 8601 timestamp>","prompt":"<what to do>"}

Rules:
- User timezone: %s (%s)
- Current user-local time: %s
- cron_expr uses standard 5-field cron in the user's local timezone: minute hour day month weekday
- run_at must be ISO 8601 with timezone offset %s unless the user explicitly specifies another timezone
- prompt is the ACTION to perform, not the scheduling part
- prompt MUST be copied verbatim from the user's message: the exact task words after the scheduling phrase, preserving case, accents, paths and URLs
- If the user says "amanhã" or relative dates, calculate from current user-local time
- If the schedule is ambiguous, unparseable, or in the past, respond with {"type":"reject"} — never guess a default time

Examples:
"agenda todo dia às 9h revisar emails" → {"type":"cron","cron_expr":"0 9 * * *","prompt":"revisar emails"}
"me lembra amanhã às 15h de fazer deploy" → {"type":"once","run_at":"2026-03-27T15:00:00%s","prompt":"fazer deploy"}
"agendar toda segunda e quarta às 10h standup" → {"type":"cron","cron_expr":"0 10 * * 1,3","prompt":"standup"}`, tzName, offsetText, now.Format(time.RFC3339), offsetText, offsetText)
}

// formatUTCOffset returns a UTC offset string like "+00:00" or "-03:00".
func formatUTCOffset(offsetSeconds int) string {
	sign := "+"
	if offsetSeconds < 0 {
		sign = "-"
		offsetSeconds = -offsetSeconds
	}
	h := offsetSeconds / 3600
	m := (offsetSeconds % 3600) / 60
	return fmt.Sprintf("%s%02d:%02d", sign, h, m)
}

// parseCronWithLLM is the slow-path cron parser used when the regex fast-path
// in cronFastParse doesn't recognize the message. now and tzName configure
// the LLM prompt with user-local time semantics.
func (bc *BotController) parseCronWithLLM(text string, now time.Time, tzName string) (*cronCreateParsed, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cronParseTimeout)
	defer cancel()
	options := bridge.RequestOptions{
		SystemPrompt: cronParseSystemPromptForLocation(now, tzName),
	}
	bc.applyConfiguredModelOptions(&options)

	result, err := bc.bridge.ExecuteSync(ctx, bridge.Request{
		Command: "query",
		Prompt:  text,
		Options: options,
	})
	if err != nil {
		return nil, err
	}

	parsed, parseErr := parseCronCreateResponse(result.Content)
	if parseErr != nil {
		log.Printf("command: cron_create LLM parse error: %v", parseErr)
		return nil, nil
	}
	return parsed, nil
}
