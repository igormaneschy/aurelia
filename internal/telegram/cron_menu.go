package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/security"
)

const cronJobsPerPage = 8

// sendCronMenu opens the owner-scoped job menu. It mirrors the /model menu
// pattern: one inline button per item, pagination, and a detail view with the
// operations available for that item.
func (bc *BotController) sendCronMenu(c telebot.Context, page int, edit bool) error {
	return bc.sendCronMenuMessage(c, page, edit, "")
}

// clampCronMenuPage keeps a requested page inside the available range.
func clampCronMenuPage(page, totalPages int) int {
	if page < 0 {
		return 0
	}
	if page >= totalPages {
		return totalPages - 1
	}
	return page
}

// sendCronEmptyMenu renders the empty state: creation hint, close button
// and, in groups, the pointer to the private chat.
func sendCronEmptyMenu(c telebot.Context, edit bool, prefix string) error {
	menu := &telebot.ReplyMarkup{}
	rows := []telebot.Row{
		menu.Row(menu.Data("➕ Novo job", "cron_menu", "help", "0")),
		menu.Row(menu.Data("❌ Fechar", "cron_menu", "close", "0")),
	}
	menu.Inline(rows...)
	head := "Nenhum job cron cadastrado."
	if c.Chat().Type != telebot.ChatPrivate {
		head = "Nenhum job cron neste chat ou tópico."
	}
	text := head + "\n\nUse /cron add ou /cron once para criar um job."
	if c.Chat().Type != telebot.ChatPrivate {
		text += "\n\n" + cronGroupPrivateListNote
	}
	return sendOrEditCronPanel(c, edit, withCronMenuPrefix(prefix, text), menu)
}

func (bc *BotController) sendCronMenuMessage(c telebot.Context, page int, edit bool, prefix string) error {
	if bc.cronHandler == nil {
		return sendOrEditCronPanel(c, edit, "Cron não está disponível.", nil)
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, owner)
	if err != nil {
		log.Printf("cron menu: list jobs for owner %s: %v", owner, err)
		return sendOrEditCronPanel(c, edit, "Não foi possível listar os jobs. Tente novamente.", nil)
	}
	jobs = cronJobsVisibleInChat(jobs, c)
	sortCronMenuJobs(jobs)

	totalPages := 1
	if len(jobs) > 0 {
		totalPages = (len(jobs) + cronJobsPerPage - 1) / cronJobsPerPage
	}
	page = clampCronMenuPage(page, totalPages)

	if len(jobs) == 0 {
		return sendCronEmptyMenu(c, edit, prefix)
	}

	menu := &telebot.ReplyMarkup{}
	var rows []telebot.Row

	start := page * cronJobsPerPage
	end := start + cronJobsPerPage
	if end > len(jobs) {
		end = len(jobs)
	}
	vBase := bc.cronViewForChat(c, cron.CronJob{})
	for _, job := range jobs[start:end] {
		v := vBase
		v.Job = job
		rows = append(rows, menu.Row(menu.Data(cronJobButtonLabel(job, v), "cron_menu", "detail", cronMenuToken(job.ID))))
	}

	var nav []telebot.Btn
	if page > 0 {
		nav = append(nav, menu.Data("◀", "cron_menu", "list", strconv.Itoa(page-1)))
	}
	nav = append(nav, menu.Data(fmt.Sprintf("%d/%d", page+1, totalPages), "cron_menu", "list", strconv.Itoa(page)))
	if page < totalPages-1 {
		nav = append(nav, menu.Data("▶", "cron_menu", "list", strconv.Itoa(page+1)))
	}
	rows = append(rows, nav)
	rows = append(rows, menu.Row(
		menu.Data("🔄 Atualizar", "cron_menu", "list", strconv.Itoa(page)),
		menu.Data("➕ Novo job", "cron_menu", "help", "0"),
	))
	rows = append(rows, menu.Row(menu.Data("❌ Fechar", "cron_menu", "close", "0")))
	menu.Inline(rows...)

	text := fmt.Sprintf("Jobs cron — página %d/%d\n\nEscolha um job para pausar, retomar, revisar ou excluir.\n▶️ ativo · ⏸️ pausado · ⏹️ encerrado · ⏳ revisão pendente · ✅ aprovado", page+1, totalPages)
	if c.Chat().Type != telebot.ChatPrivate {
		text += "\n\n" + cronGroupPrivateListNote
	}
	return sendOrEditCronPanel(c, edit, withCronMenuPrefix(prefix, text), menu)
}

func (bc *BotController) sendCronJobMenuMessage(c telebot.Context, token string, edit bool, prefix string) error {
	if bc.cronHandler == nil {
		return sendOrEditCronPanel(c, edit, "Cron não está disponível.", nil)
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token, c)
	if err != nil {
		log.Printf("cron menu: get job token %s for owner %s: %v", token, owner, err)
		return sendOrEditCronPanel(c, edit, "Não foi possível abrir o job. Tente novamente.", nil)
	}
	if job == nil {
		return bc.cronJobGone(c)
	}
	// One view with its review feeds every group-safety decision here:
	// the unsafe-content check and the Ativar digest alike.
	review := bc.pendingReviewForDisplay(ctx, job.ID, owner)
	v := bc.cronViewForChat(c, *job)
	v.Review = review
	activateDigest := ""
	if review != nil && cronActivationOffered(*job, v) {
		activateDigest = review.Digest
	}
	text := withCronMenuPrefix(prefix, formatCronJobDetail(*job, v))
	return sendOrEditCronPanel(c, edit, text, bc.cronJobActions(c, *job, activateDigest))
}

func (bc *BotController) sendCronDeleteConfirm(c telebot.Context, owner, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token, c)
	if err != nil {
		log.Printf("cron menu: get job token %s for delete confirmation: %v", token, err)
		return c.Edit("Não foi possível abrir o job. Tente novamente.")
	}
	if job == nil {
		return bc.cronJobGone(c)
	}
	review := bc.pendingReviewForDisplay(ctx, job.ID, owner)
	v := bc.cronViewForChat(c, *job)
	v.Review = review
	text := fmt.Sprintf("Excluir o job?\n\nTipo: %s\nQuando: %s\nPrompt: %s\n\nEssa ação remove o job e a aprovação. Uma execução já iniciada não é cancelada.",
		job.ScheduleType, cronSchedulePhrase(*job, v), cronTaskDisplayText(*job, v, 200))
	menu := &telebot.ReplyMarkup{}
	menu.Inline(
		menu.Row(menu.Data("🗑 Confirmar exclusão", "cron_menu", "delete", token)),
		menu.Row(menu.Data("← Cancelar", "cron_menu", "detail", token)),
	)
	return c.Edit(text, menu)
}

func (bc *BotController) handleCronMenuCallback(c telebot.Context) error {
	if c.Callback() == nil || c.Chat() == nil || c.Sender() == nil || bc.cronHandler == nil {
		return nil
	}
	// Permission first: a denied sender gets exactly one answer, the
	// alert — never a silent ack followed by an alert.
	if !bc.isAllowedUser(c.Sender().ID) {
		return c.Respond(&telebot.CallbackResponse{Text: "Permissão negada.", ShowAlert: true})
	}
	parts := parseCronMenuCallbackData(c.Data())
	if len(parts) == 0 {
		_ = c.Respond(&telebot.CallbackResponse{})
		return nil
	}
	// Every branch answers the callback exactly once, here: a group
	// job-gone refusal answers with an alert, everything else with a
	// silent ack. The visible edit/send happens before the ack.
	err := bc.dispatchCronMenuAction(c, parts)
	if errors.Is(err, errCronMenuJobGone) {
		return c.Respond(&telebot.CallbackResponse{Text: "Job não encontrado.", ShowAlert: true})
	}
	_ = c.Respond(&telebot.CallbackResponse{})
	return err
}

// dispatchCronMenuAction routes a parsed cron menu callback to its owner.
func (bc *BotController) dispatchCronMenuAction(c telebot.Context, parts []string) error {
	action := parts[0]
	arg := ""
	if len(parts) > 1 {
		arg = parts[1]
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)

	if handled, err := bc.dispatchCronReviewAction(c, action, arg, owner); handled {
		return err
	}

	switch action {
	case "list":
		page, _ := strconv.Atoi(arg)
		return bc.sendCronMenu(c, page, true)
	case "detail":
		return bc.sendCronJobMenuMessage(c, arg, true, "")
	case "activate":
		if len(parts) < 3 {
			return nil
		}
		return bc.cronMenuActivate(c, owner, parts[1], parts[2])
	case "help":
		return bc.sendCronMenuHelp(c)
	case "pause":
		return bc.cronMenuPauseResume(c, owner, arg, false)
	case "resume":
		return bc.cronMenuPauseResume(c, owner, arg, true)
	case "delete_confirm":
		return bc.sendCronDeleteConfirm(c, owner, arg)
	case "delete":
		return bc.cronMenuDelete(c, owner, arg)
	case "close":
		return c.Edit("Menu de jobs fechado.", &telebot.ReplyMarkup{})
	default:
		return nil
	}
}

// dispatchCronReviewAction owns the review/revoke family: review and
// revoke resolve through cronPrivateReviewJob (private-only), and
// review_private points the group tapper to the private chat. ok=false
// means the action belongs to the lifecycle switch instead.
func (bc *BotController) dispatchCronReviewAction(c telebot.Context, action, arg, owner string) (bool, error) {
	switch action {
	case "review":
		job, ok, err := bc.cronPrivateReviewJob(c, owner, arg, "A revisão e a aprovação só podem ser feitas na conversa privada com o bot.")
		if !ok {
			return true, err
		}
		return true, bc.sendCronReview(c, job.ID)
	case "review_private":
		return true, c.Edit("Abra a conversa privada com o bot e use /cron para revisar este job.")
	case "revoke":
		job, ok, err := bc.cronPrivateReviewJob(c, owner, arg, "A revogação só pode ser feita na conversa privada com o bot.")
		if !ok {
			return true, err
		}
		revCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := bc.cronReviews.Revoke(revCtx, job.ID, owner); err != nil {
			log.Printf("cron menu: revoke job %s for owner %s: %v", job.ID, owner, err)
			return true, c.Edit("Aprovação não encontrada ou já removida.")
		}
		return true, bc.sendCronJobMenuMessage(c, arg, true, "✅ Aprovação revogada.")
	}
	return false, nil
}

func (bc *BotController) cronMenuPauseResume(c telebot.Context, owner, token string, resume bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token, c)
	if err != nil || job == nil {
		return bc.cronJobGone(c)
	}
	prefix := "⏸ Job pausado."
	if resume {
		prefix = "▶️ Job retomado."
		err = bc.cronHandler.service.ResumeJobByOwner(ctx, owner, job.ID)
	} else {
		err = bc.cronHandler.service.PauseJobByOwner(ctx, owner, job.ID)
	}
	if err != nil {
		log.Printf("cron menu: pause/resume job %s for owner %s: %v", job.ID, owner, err)
		return c.Edit("Não foi possível alterar o job. Atualize a lista e tente novamente.")
	}
	return bc.sendCronJobMenuMessage(c, token, true, prefix)
}

func (bc *BotController) cronMenuDelete(c telebot.Context, owner, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token, c)
	if err != nil || job == nil {
		return bc.cronJobGone(c)
	}
	if err := bc.cronHandler.service.DeleteJobByOwner(ctx, owner, job.ID); err != nil {
		log.Printf("cron menu: delete job %s for owner %s: %v", job.ID, owner, err)
		return c.Edit("Não foi possível excluir o job. Atualize a lista e tente novamente.")
	}
	return bc.sendCronMenuMessage(c, 0, true, "✅ Job removido.")
}

func (bc *BotController) sendCronMenuHelp(c telebot.Context) error {
	menu := &telebot.ReplyMarkup{}
	menu.Inline(
		menu.Row(menu.Data("← Jobs", "cron_menu", "list", "0")),
		menu.Row(menu.Data("❌ Fechar", "cron_menu", "close", "0")),
	)
	text := "Criar jobs\n\n" +
		"Use os comandos de texto:\n" +
		"/cron add \"0 9 * * *\" \"prompt\" [--cwd <path>] [--mcp-server <servidor>[/<ferramenta>]] [--mcp-servers <a,b>] [--allow-memory-admin]\n" +
		"/cron once \"2026-12-09T19:00:00Z\" \"prompt\" ...\n\n" +
		"No menu, use os botões para pausar, retomar, revisar, revogar e excluir. A revisão e a revogação só funcionam na conversa privada."
	return c.Edit(text, menu)
}

func (bc *BotController) cronJobActions(c telebot.Context, job cron.CronJob, activateDigest string) *telebot.ReplyMarkup {
	menu := &telebot.ReplyMarkup{}
	token := cronMenuToken(job.ID)
	var rows []telebot.Row
	rows = append(rows, cronPauseResumeButton(menu, job, token)...)

	// Pending jobs that can still run offer Ativar here; unsafe group
	// content withholds the button (the private review remains).
	if cronPending(job) && activateDigest != "" && cronJobCanRun(job) {
		rows = append(rows, menu.Row(menu.Data("⚡ Ativar", "cron_menu", "activate", token, activateDigest)))
	}

	canReview := !job.ApprovalRecorded && (job.Active || job.NextRunAt != nil)
	if canReview {
		if c.Chat().Type == telebot.ChatPrivate {
			rows = append(rows, menu.Row(menu.Data("🔐 Revisar", "cron_menu", "review", token)))
		} else {
			rows = append(rows, menu.Row(menu.Data("🔐 Revisar no privado", "cron_menu", "review_private", token)))
		}
	} else if job.ApprovalRecorded && c.Chat().Type == telebot.ChatPrivate && bc.cronReviews != nil {
		rows = append(rows, menu.Row(menu.Data("🚫 Revogar aprovação", "cron_menu", "revoke", token)))
	}

	rows = append(rows, menu.Row(menu.Data("🗑 Excluir", "cron_menu", "delete_confirm", token)))
	rows = append(rows, menu.Row(
		menu.Data("🔄 Atualizar", "cron_menu", "detail", token),
		menu.Data("← Jobs", "cron_menu", "list", "0"),
	))
	rows = append(rows, menu.Row(menu.Data("❌ Fechar", "cron_menu", "close", "0")))
	menu.Inline(rows...)
	return menu
}

// cronJobsVisibleInChat scopes the owner's jobs to the tapping chat: in a
// group only the jobs targeting this chat and thread are listed — jobs of
// other chats or topics stay private to their own chat — while a private
// chat sees all of the owner's jobs. Paging, refresh, back and
// detail/action resolution all go through this scope.
func cronJobsVisibleInChat(jobs []cron.CronJob, c telebot.Context) []cron.CronJob {
	if c.Chat() == nil || c.Chat().Type == telebot.ChatPrivate {
		return jobs
	}
	var out []cron.CronJob
	for _, j := range jobs {
		if j.TargetChatID == c.Chat().ID && j.TargetThreadID == c.Message().ThreadID {
			out = append(out, j)
		}
	}
	return out
}

// cronPauseResumeButton is the shared pause/resume control: Pausar only
// for approved active jobs (a pending job, even an active one e.g. after
// a revocation, is managed through Ativar); Retomar for paused jobs that
// can still run; nothing for concluded jobs.
func cronPauseResumeButton(menu *telebot.ReplyMarkup, job cron.CronJob, token string) []telebot.Row {
	var rows []telebot.Row
	if job.Active && !cronPending(job) {
		rows = append(rows, menu.Row(menu.Data("⏸ Pausar", "cron_menu", "pause", token)))
	} else if !job.Active && cronJobCanRun(job) {
		rows = append(rows, menu.Row(menu.Data("▶️ Retomar", "cron_menu", "resume", token)))
	}
	return rows
}

// errCronMenuTokenAmbiguous means an 8-hex token matches more than one of
// the owner's jobs: the tap is refused and the list refreshed rather than
// acting on an arbitrary first match.
var errCronMenuTokenAmbiguous = errors.New("cron menu token matches multiple jobs")

func (bc *BotController) resolveCronMenuJob(ctx context.Context, owner, token string, c telebot.Context) (*cron.CronJob, error) {
	jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, owner)
	if err != nil {
		return nil, err
	}
	jobs = cronJobsVisibleInChat(jobs, c)
	var match *cron.CronJob
	count := 0
	for i := range jobs {
		if cronMenuToken(jobs[i].ID) == token {
			count++
			if match == nil {
				job := jobs[i]
				match = &job
			}
		}
	}
	if count > 1 {
		return nil, errCronMenuTokenAmbiguous
	}
	return match, nil
}

// cronJobGone answers a tap whose job cannot be resolved for the tapper.
// In a private chat the tapper can only be the owner, so refreshing the
// list is safe; in a group it returns errCronMenuJobGone and the callback
// caller answers with an alert — the owner's message is never edited or
// replaced, and the callback is answered exactly once.
func (bc *BotController) cronJobGone(c telebot.Context) error {
	if c.Chat() != nil && c.Chat().Type == telebot.ChatPrivate {
		return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
	}
	return errCronMenuJobGone
}

// errCronMenuJobGone marks a group tap whose job is not visible there; the
// callback layer answers it with the single alert.
var errCronMenuJobGone = errors.New("cron menu job not found for this chat")

// cronMenuToken keeps callback data short and stable even for long scheduled
// agent job IDs. The full ID stays in the detail text and owner-scoped lookups.
func cronMenuToken(jobID string) string {
	sum := sha256.Sum256([]byte(jobID))
	return hex.EncodeToString(sum[:4])
}

func sortCronMenuJobs(jobs []cron.CronJob) {
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].Active != jobs[j].Active {
			return jobs[i].Active
		}
		if jobs[i].ApprovalRecorded != jobs[j].ApprovalRecorded {
			return !jobs[i].ApprovalRecorded
		}
		return jobs[i].ID < jobs[j].ID
	})
}

func cronJobButtonLabel(job cron.CronJob, v cronViewData) string {
	state := "⏸️"
	concludedOnce := cronJobConcludedOnce(job)
	if job.Active {
		state = "▶️"
	} else if concludedOnce {
		state = "⏹️"
	}
	approval := "⏳"
	if job.ApprovalRecorded {
		approval = "✅"
	}
	if concludedOnce {
		approval = ""
	}
	label := fmt.Sprintf("%s%s %s · %s · %s", state, approval, shortRunID(job.ID), cronSchedulePhrase(job, v), cronGroupSafeLabelTask(job, v))
	return truncateTelegram(label, 60)
}

// cronPrivateReviewJob resolves the job for a private-only review or
// revoke action. It answers in the tapped message when the action cannot
// run here (group chat, no review surface, job gone) and reports whether
// the caller may proceed.
func (bc *BotController) cronPrivateReviewJob(c telebot.Context, owner, arg, refusal string) (*cron.CronJob, bool, error) {
	if c.Chat().Type != telebot.ChatPrivate {
		return nil, false, c.Edit(refusal)
	}
	if bc.cronReviews == nil {
		return nil, false, c.Edit("Revisão indisponível no momento.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, arg, c)
	if err != nil || job == nil {
		return nil, false, bc.cronJobGone(c)
	}
	return job, true, nil
}

// cronJobConcludedOnce reports a one-shot job that ran out: inactive,
// no next run, of type once.
func cronJobConcludedOnce(job cron.CronJob) bool {
	return !job.Active && job.NextRunAt == nil && job.ScheduleType == "once"
}

// cronDetailStatus returns the status and approval segments of the detail.
func cronDetailStatus(job cron.CronJob) (string, string) {
	status := "⏸️ pausado"
	if job.Active {
		status = "▶️ ativo"
	} else if cronJobConcludedOnce(job) {
		status = "⏹️ encerrado"
	}
	approval := "⏳ revisão pendente"
	if job.ApprovalRecorded {
		approval = "✅ revisão registrada (sujeita à validação ao executar)"
	}
	return status, approval
}

// cronDetailGrantLines returns the MCP, memory-admin and directory lines;
// the directory is only shown outside groups.
func cronDetailGrantLines(job cron.CronJob, v cronViewData) []string {
	mcp := "nenhum"
	if len(job.MCPServers) > 0 {
		mcp = sanitizeCronMenuText(strings.Join(job.MCPServers, ", "))
	}
	memoryAdmin := "não"
	if job.AllowMemoryAdmin {
		memoryAdmin = "sim"
	}
	cwd := "—"
	if !v.InGroup {
		if c := sanitizeCronMenuText(job.Cwd); c != "" {
			cwd = c
		}
	}
	return []string{"MCP: " + mcp, "Memory admin: " + memoryAdmin, "Diretório: " + cwd}
}

func formatCronJobDetail(job cron.CronJob, v cronViewData) string {
	status, approval := cronDetailStatus(job)
	last := cronStatusLabel(job.LastStatus)
	if job.LastRunAt != nil {
		last = fmt.Sprintf("%s em %s", last, job.LastRunAt.Format("02/01/2006 15:04"))
	}
	lines := []string{
		fmt.Sprintf("Job cron %s", job.ID),
		"",
		"Status: " + status,
		"Tipo: " + job.ScheduleType,
		"Quando: " + cronSchedulePhrase(job, v),
		"Próxima execução: " + cronNextRunLine(job, v),
		"Última execução: " + last,
		"Aprovação: " + approval,
	}
	lines = append(lines, cronDetailGrantLines(job, v)...)
	lines = append(lines, "Prompt:\n"+cronTaskDisplayText(job, v, 800))
	text := strings.Join(lines, "\n")
	if v.Review != nil {
		text += "\n\n" + cronPermissionSummary(v.Review)
	}
	if cronJobConcludedOnce(job) {
		text += "\n\nJob de execução única encerrado; para rodar de novo, crie um novo /cron once."
	}
	if cronPending(job) {
		text += "\n\nAguarda ativação: o job só executa após a sua confirmação (Ativar)."
	}
	if v.InGroup {
		text += "\n\n" + cronGroupWithheldFields
	}
	return text
}

func cronStatusLabel(status string) string {
	switch status {
	case "success":
		return "sucesso"
	case "failed":
		return "falha"
	case "interrupted":
		return "interrompido"
	case "running":
		return "em execução"
	case "", "idle":
		return "nunca executado"
	default:
		return status
	}
}

func sendOrEditCronPanel(c telebot.Context, edit bool, text string, menu *telebot.ReplyMarkup) error {
	if edit {
		if menu != nil {
			return c.Edit(text, menu)
		}
		return c.Edit(text, &telebot.ReplyMarkup{})
	}
	opts := &telebot.SendOptions{ThreadID: c.Message().ThreadID}
	if menu != nil {
		return c.Send(text, opts, menu)
	}
	return c.Send(text, opts)
}

func withCronMenuPrefix(prefix, text string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return text
	}
	return prefix + "\n\n" + text
}

func sanitizeCronMenuText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, text)
}

// parseCronMenuCallbackData returns action and payload. Telebot's registered
// unique handler receives the bare payload (action|payload); the complete
// "\f<unique>|action|payload" form and a plain unique prefix are accepted
// defensively for direct tests and non-unique callback paths.
func parseCronMenuCallbackData(data string) []string {
	if strings.HasPrefix(data, "\f") {
		data = strings.TrimPrefix(data, "\f")
		if idx := strings.IndexByte(data, '|'); idx >= 0 {
			data = data[idx+1:]
		}
	} else if strings.HasPrefix(data, "cron_menu|") {
		data = strings.TrimPrefix(data, "cron_menu|")
	}
	if data == "" {
		return nil
	}
	return strings.Split(data, "|")
}

// cronViewForChat builds the presentation view for a job rendered in the
// current chat: profile timezone, group flag and the current placement.
func (bc *BotController) cronViewForChat(c telebot.Context, job cron.CronJob) cronViewData {
	tzName, loc := bc.userTimezone(safeSenderID(c.Sender()))
	return cronViewData{
		Job: job, InGroup: c.Chat().Type != telebot.ChatPrivate,
		Now: time.Now(), Loc: loc, TZName: tzName,
		HereChatID: c.Chat().ID, HereThreadID: c.Message().ThreadID,
		SensitivePatterns: bc.sensitivePatterns(),
	}
}

// sensitivePatterns is the single source of the sensitive-path patterns used
// by group-safe labels: the security config's, or the shipped defaults.
func (bc *BotController) sensitivePatterns() []string {
	if bc.config != nil && len(bc.config.SecurityConfig.SensitivePathPatterns) > 0 {
		return bc.config.SecurityConfig.SensitivePathPatterns
	}
	return security.DefaultConfig().SensitivePathPatterns
}
