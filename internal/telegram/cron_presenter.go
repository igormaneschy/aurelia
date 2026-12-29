package telegram

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/security"
)

// The cron surfaces (creation reply, menu detail, activation cards) render
// from one view of a job: cronViewData. The main message never shows the
// job UUID, the raw cron expression or any hash — those live under
// Detalhes — and group surfaces withhold unsafe content with a pointer to
// the private review.

const (
	// cronTaskDisplayLimit is the bound above which a task cannot be
	// presented safely (the same bound the private review enforces).
	cronTaskDisplayLimit = 3500

	cronGroupUnsafeTask = "O conteúdo desta tarefa não pode ser exibido com segurança neste chat; veja a revisão privada."

	cronGroupWithheldFields = "Diretório, padrões de caminhos sensíveis e o hash da configuração MCP ficam ocultos neste chat; estão na revisão privada."

	// cronTelegramMessageLimit is Telegram's hard message bound: a rendered
	// confirmation must stay under it after escaping, without splitting an
	// escaped entity.
	cronTelegramMessageLimit = 4096

	// cronTaskTooLongNote replaces a pending task too long to show in full;
	// callers withhold Ativar in that case (cronTaskFitsBudget). The
	// private review also refuses such text, so the note never promises
	// it: it asks for a shorter task instead.
	cronTaskTooLongNote = "A tarefa é longa demais para caber inteira neste cartão e não pode ser ativada por aqui; crie um novo agendamento com uma tarefa mais curta."

	// cronTaskTruncatedMarker makes an active job's truncation visible.
	cronTaskTruncatedMarker = "…(tarefa truncada)"

	// cronGroupPrivateListNote accompanies a group menu list: the group
	// only ever shows the jobs targeting this chat and thread.
	cronGroupPrivateListNote = "A lista completa está na conversa privada com o bot."
)

var cronHTMLEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// escapeCronHTML escapes user-derived text for the HTML parse mode used by
// the cron confirmation surfaces.
func escapeCronHTML(s string) string { return cronHTMLEscape.Replace(s) }

// cronViewData is the shared presentation input for the creation reply, the
// menu detail and the activation cards.
type cronViewData struct {
	Job          cron.CronJob
	Review       *cron.ApprovalReview // permission summary source for pending jobs; may be nil
	InGroup      bool
	Now          time.Time
	Loc          *time.Location
	TZName       string // profile timezone name; "" falls back to UTC
	HereChatID   int64
	HereThreadID int
	// SensitivePatterns are the policy-owner sensitive-path patterns
	// used for group-safe list labels; empty falls back to the defaults.
	SensitivePatterns []string
	// State is the confirmation state this view renders; the zero value is
	// the creation reply's pending state. cronTaskFitsBudget measures it.
	State cronConfirmationState
	// Notes are suffix notes a card owes its owner (expiry, fallback). They
	// are part of the rendered text and so of the budget.
	Notes string
}

// cronPending reports whether a job still awaits human activation.
func cronPending(job cron.CronJob) bool { return !job.ApprovalRecorded }

// cronAwaitsActivation reports whether a confirmation state presents a job
// still awaiting activation: the creation reply or an activation card.
func cronAwaitsActivation(state cronConfirmationState) bool {
	return state == cronConfirmCreatedPending || state == cronConfirmActivationCard
}

// cronAwaitReason explains why a job awaits activation. Agent and CLI tasks
// always need it; a Telegram request needs it when it was not direct.
func cronAwaitReason(state cronConfirmationState) string {
	if state == cronConfirmActivationCard {
		return "\nTarefas criadas pelo agente ou pela CLI sempre precisam da sua ativação antes da primeira execução.\n"
	}
	return "\nAguarda ativação porque todo agendamento precisa da sua confirmação antes da primeira execução, e este pedido não cumpriu os requisitos para aprovação automática.\n"
}

// cronReviewSensitivePaths extracts the sensitive-path patterns bound to a
// prepared review, for the group unsafe-content check.
func cronReviewSensitivePaths(review *cron.ApprovalReview) []string {
	if review == nil {
		return nil
	}
	return review.Security.SensitivePaths
}

// cronTaskSafeForGroup reports whether a job's task may be displayed on a
// group surface: within the display limit, free of hidden/control
// characters, and not matching secret or sensitive-path patterns. The
// pipeline's credential redaction is the secret detector: text the
// redactor rewrites carries a secret.
func cronTaskSafeForGroup(job cron.CronJob, sensitivePaths []string) bool {
	if len(job.Prompt) > cronTaskDisplayLimit {
		return false
	}
	if containsHiddenReviewCharacters(job.Prompt) {
		return false
	}
	return !cronPromptMatchesSecretsOrPaths(job.Prompt, sensitivePaths)
}

// cronPromptMatchesSecretsOrPaths reports whether the prompt matches secret
// patterns (per the redactor) or contains any of the review's sensitive
// path patterns.
func cronPromptMatchesSecretsOrPaths(prompt string, sensitivePaths []string) bool {
	if pipelinepkg.RedactSecrets(prompt) != prompt {
		return true
	}
	for _, p := range sensitivePaths {
		if strings.TrimSpace(p) != "" && strings.Contains(prompt, p) {
			return true
		}
	}
	return false
}

// cronTaskDisplayText returns the task as shown on a surface: redacted
// before truncation, control characters stripped, or the group-withholding
// note when the content is unsafe for a group. Callers escape the result
// for their parse mode. limit is the surface's display bound.
func cronTaskDisplayText(job cron.CronJob, v cronViewData, limit int) string {
	// Fail closed in groups: without a prepared review the sensitive-path
	// patterns cannot be checked, so the task is withheld.
	if v.InGroup && (v.Review == nil || !cronTaskSafeForGroup(job, cronReviewSensitivePaths(v.Review))) {
		return cronGroupUnsafeTask
	}
	task := strings.TrimSpace(job.Prompt)
	task = pipelinepkg.RedactSecrets(task)
	task = sanitizeCronMenuText(task)
	if len(task) > limit {
		task = truncateTelegram(task, limit)
	}
	return task
}

// cronGroupSafeLabelTask returns the list label's task segment: redaction
// before truncation, control characters stripped. In a group the content
// must be group-safe — the sensitive patterns come from the security policy
// owner, not a per-row review — otherwise the segment is an oculto marker.
func cronGroupSafeLabelTask(job cron.CronJob, v cronViewData) string {
	task := pipelinepkg.RedactSecrets(strings.TrimSpace(job.Prompt))
	task = sanitizeCronMenuText(task)
	patterns := v.SensitivePatterns
	if len(patterns) == 0 {
		patterns = security.DefaultConfig().SensitivePathPatterns
	}
	if v.InGroup && !cronTaskSafeForGroup(job, patterns) {
		return "🔒 oculto"
	}
	return truncateTelegram(strings.Join(strings.Fields(task), " "), 28)
}

// cronSchedulePhrase renders the schedule as Portuguese prose in the
// owner's profile timezone; never the raw cron expression.
func cronSchedulePhrase(job cron.CronJob, v cronViewData) string {
	loc := v.Loc
	if loc == nil {
		loc = time.UTC
	}
	s := cronScheduleText{Type: job.ScheduleType, CronExpr: job.CronExpr}
	if job.RunAt != nil {
		s.RunAt = job.RunAt.Format(time.RFC3339)
	}
	return formatCronSchedulePT(s, v.Now, loc)
}

// cronNextRunLine renders the next run in the owner's profile timezone,
// naming the timezone (UTC when no profile timezone is set).
func cronNextRunLine(job cron.CronJob, v cronViewData) string {
	if job.NextRunAt == nil {
		return "—"
	}
	loc := v.Loc
	if loc == nil {
		loc = time.UTC
	}
	tz := strings.TrimSpace(v.TZName)
	if tz == "" {
		tz = "UTC"
	}
	return escapeCronHTML(job.NextRunAt.In(loc).Format("02/01/2006 15:04") + " (" + tz + ")")
}

// cronDeliveryPlace names where the job's output is delivered.
func cronDeliveryPlace(job cron.CronJob, v cronViewData) string {
	if job.TargetChatID == 0 {
		return "sem entrega no Telegram (job interno)"
	}
	if job.TargetChatID == v.HereChatID && job.TargetThreadID == v.HereThreadID {
		if v.HereThreadID > 0 {
			return "neste tópico"
		}
		return "neste chat"
	}
	place := fmt.Sprintf("chat %d", job.TargetChatID)
	if job.TargetThreadID > 0 {
		place += fmt.Sprintf(", tópico %d", job.TargetThreadID)
	}
	return place
}

// cronConfirmationState selects the creation-reply headline.
type cronConfirmationState int

const (
	cronConfirmCreatedPending cronConfirmationState = iota
	cronConfirmCreatedActive
	cronConfirmActivated
	cronConfirmActivationCard
)

// renderCronConfirmation renders the main message for a creation reply, an
// activation card or a refreshed card: the task as stored, the schedule, the
// next run in the owner's profile timezone (named), the delivery place and, in
// a private view with a review, the directory. Group views never show the
// directory. UUID, cron expression and hash appear only under Detalhes.
func renderCronConfirmation(v cronViewData, state cronConfirmationState) string {
	return renderCronConfirmationBudget(v, state, cronTelegramMessageLimit)
}

// renderCronConfirmationBudget renders the confirmation with the task
// bounded so the whole escaped message stays under limit. A pending task
// that cannot be shown in full is replaced by a pointer to the private
// review (callers withhold Ativar via cronTaskFitsBudget); an active job
// shows a visibly truncated task.
func renderCronConfirmationBudget(v cronViewData, state cronConfirmationState, limit int) string {
	v.State = state
	// An awaiting state never truncates: the full text fits, or the too-long
	// note replaces the task and callers withhold Ativar (cronTaskFitsBudget).
	if cronAwaitsActivation(state) {
		if !cronTaskFitsBudget(v, limit) {
			return renderConfirmationBody(v, state, cronTaskTooLongNote)
		}
		return renderConfirmationBody(v, state, cronTaskDisplayText(v.Job, v, cronTaskDisplayLimit))
	}
	taskDisplay := cronTaskDisplayText(v.Job, v, math.MaxInt)
	text := renderConfirmationBody(v, state, taskDisplay)
	if len(text) < limit {
		return text
	}
	fixed := len(text) - len(escapeCronHTML(taskDisplay))
	// The 1-byte margin keeps the result strictly under the limit.
	avail := limit - fixed - len(cronTaskTruncatedMarker) - 1
	return renderConfirmationBody(v, state, cronTruncateEscapedTask(taskDisplay, avail))
}

// renderConfirmationBody assembles the confirmation message with the given
// task display segment.
func renderConfirmationBody(v cronViewData, state cronConfirmationState, taskDisplay string) string {
	var b strings.Builder
	switch state {
	case cronConfirmCreatedActive:
		b.WriteString("✅ Agendamento criado e ativo.\n\n")
	case cronConfirmActivated:
		b.WriteString("✅ Agendamento ativado.\n\n")
	case cronConfirmActivationCard:
		b.WriteString("🔔 Agendamento criado pelo agente ou pela CLI — aguardando sua ativação.\n\n")
	default:
		b.WriteString("⏳ Agendamento criado — aguardando ativação.\n\n")
	}
	b.WriteString("Tarefa: " + escapeCronHTML(taskDisplay) + "\n")
	b.WriteString("Agendamento: " + escapeCronHTML(cronSchedulePhrase(v.Job, v)) + "\n")
	b.WriteString("Próxima execução: " + cronNextRunLine(v.Job, v) + "\n")
	b.WriteString("Entrega: " + escapeCronHTML(cronDeliveryPlace(v.Job, v)) + "\n")
	if cronAwaitsActivation(state) {
		b.WriteString(cronAwaitReason(state))
		if v.Review != nil {
			b.WriteString("\n" + cronPermissionSummary(v.Review))
		}
	}
	if !v.InGroup && v.Review != nil && v.Review.Security.Cwd != "" {
		if cronAwaitsActivation(state) {
			// The permission block ends without a newline; close its line first.
			b.WriteString("\n")
		}
		b.WriteString("Diretório: " + escapeCronHTML(v.Review.Security.Cwd) + "\n")
	}
	if v.InGroup {
		b.WriteString("\n" + cronGroupWithheldFields + "\n")
	}
	b.WriteString(v.Notes)
	return b.String()
}

// cronTruncateEscapedTask cuts the raw task so its escaped form fits in
// budget bytes and appends the truncation marker. Cutting the raw task
// (never the escaped string) keeps escaped entities whole; the cut lands
// on a rune boundary.
func cronTruncateEscapedTask(taskDisplay string, budget int) string {
	if budget <= 0 {
		return cronTaskTruncatedMarker
	}
	lo, hi := 0, len(taskDisplay)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if len(escapeCronHTML(taskDisplay[:mid])) <= budget {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	for lo > 0 && !utf8.RuneStart(taskDisplay[lo]) {
		lo--
	}
	return taskDisplay[:lo] + cronTaskTruncatedMarker
}

// cronTaskFitsBudget reports whether the task can be shown in full within
// limit alongside every fixed part; callers use it to withhold Ativar. A
// task over the display limit never fits: a pending job must not be
// activated from a truncated view.
func cronTaskFitsBudget(v cronViewData, limit int) bool {
	if len(cronTaskDisplayText(v.Job, v, math.MaxInt)) > cronTaskDisplayLimit {
		return false
	}
	display := cronTaskDisplayText(v.Job, v, cronTaskDisplayLimit)
	return len(renderConfirmationBody(v, v.State, display)) < limit
}

// Shown with a tool-only grant: the job can call only the listed tools.
const (
	mcpRuleToolsOnly = "Somente as ferramentas listadas podem ser chamadas."
	mcpRuleMixed     = "Servidores por ferramenta aceitam só as listadas; servidores inteiros aceitam qualquer tool exposta por eles."
)

// mcpGrantRule states what the MCP tool grants allow. Every server granted per tool gives the tool-only rule.
func mcpGrantRule(review *cron.ApprovalReview) string {
	if len(review.MCPTools) == len(review.MCPServers) {
		return mcpRuleToolsOnly
	}
	return mcpRuleMixed
}

// cronPermissionSummary renders the permission block a pending message
// carries: profile, tools, MCP grants and memory-admin status. Tools are
// named one per line; the MCP configuration hash is never shown.
func cronPermissionSummary(review *cron.ApprovalReview) string {
	mcp := "nenhum"
	if len(review.MCPServers) > 0 {
		mcp = mcpWholeServers(review) + mcpToolLines(review)
	}
	rule := ""
	if len(review.MCPTools) > 0 {
		rule = "\n" + mcpGrantRule(review)
	}
	tools := "—"
	if len(review.AllowedTools) > 0 {
		tools = strings.Join(review.AllowedTools, ", ")
	}
	memory := "não"
	if review.AllowMemoryAdmin {
		memory = "sim"
	}
	return fmt.Sprintf("Permissões:\nPerfil: %s\nFerramentas: %s\nServidores MCP: %s%s\nMemória admin: %s",
		escapeCronHTML(review.Security.Profile), escapeCronHTML(tools), escapeCronHTML(mcp), rule, memory)
}

// cronConfirmationMarkup builds the creation-reply buttons:
// Pausar/Detalhes/Excluir when active, Ativar/Detalhes/Excluir when pending.
// Ativar carries the 8-hex job token plus the current activation digest;
// without a digest there is no valid callback, so the button is omitted.
func cronConfirmationMarkup(job cron.CronJob, state cronConfirmationState, digest string) *telebot.ReplyMarkup {
	menu := &telebot.ReplyMarkup{}
	token := cronMenuToken(job.ID)
	var rows []telebot.Row
	switch state {
	case cronConfirmCreatedActive, cronConfirmActivated:
		// Same control as the menu, with the state's own approval: the
		// confirmation state means the job IS approved, so an active job
		// shows Pausar and a paused one Retomar.
		approved := job
		approved.ApprovalRecorded = true
		rows = append(rows, cronPauseResumeButton(menu, approved, token)...)
	default:
		if digest != "" {
			rows = append(rows, menu.Row(menu.Data("⚡ Ativar", "cron_menu", "activate", token, digest)))
		}
	}
	rows = append(rows, menu.Row(menu.Data("🔎 Detalhes", "cron_menu", "detail", token)))
	rows = append(rows, menu.Row(menu.Data("🗑 Excluir", "cron_menu", "delete_confirm", token)))
	menu.Inline(rows...)
	return menu
}
