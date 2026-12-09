package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

const cronJobsPerPage = 8

// sendCronMenu opens the owner-scoped job menu. It mirrors the /model menu
// pattern: one inline button per item, pagination, and a detail view with the
// operations available for that item.
func (bc *BotController) sendCronMenu(c telebot.Context, page int, edit bool) error {
	return bc.sendCronMenuMessage(c, page, edit, "")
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
	sortCronMenuJobs(jobs)

	totalPages := 1
	if len(jobs) > 0 {
		totalPages = (len(jobs) + cronJobsPerPage - 1) / cronJobsPerPage
	}
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}

	menu := &telebot.ReplyMarkup{}
	var rows []telebot.Row
	if len(jobs) == 0 {
		rows = append(rows, menu.Row(menu.Data("➕ Novo job", "cron_menu", "help", "0")))
		rows = append(rows, menu.Row(menu.Data("❌ Fechar", "cron_menu", "close", "0")))
		menu.Inline(rows...)
		text := "Nenhum job cron cadastrado.\n\nUse /cron add ou /cron once para criar um job."
		return sendOrEditCronPanel(c, edit, withCronMenuPrefix(prefix, text), menu)
	}

	start := page * cronJobsPerPage
	end := start + cronJobsPerPage
	if end > len(jobs) {
		end = len(jobs)
	}
	for _, job := range jobs[start:end] {
		rows = append(rows, menu.Row(menu.Data(cronJobButtonLabel(job), "cron_menu", "detail", cronMenuToken(job.ID))))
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
	return sendOrEditCronPanel(c, edit, withCronMenuPrefix(prefix, text), menu)
}

func (bc *BotController) sendCronJobMenuMessage(c telebot.Context, token string, edit bool, prefix string) error {
	if bc.cronHandler == nil {
		return sendOrEditCronPanel(c, edit, "Cron não está disponível.", nil)
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token)
	if err != nil {
		log.Printf("cron menu: get job token %s for owner %s: %v", token, owner, err)
		return sendOrEditCronPanel(c, edit, "Não foi possível abrir o job. Tente novamente.", nil)
	}
	if job == nil {
		return bc.sendCronMenuMessage(c, 0, edit, "Job não encontrado; a lista foi atualizada.")
	}
	text := withCronMenuPrefix(prefix, formatCronJobDetail(*job))
	return sendOrEditCronPanel(c, edit, text, bc.cronJobActions(c, *job))
}

func (bc *BotController) sendCronDeleteConfirm(c telebot.Context, owner, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token)
	if err != nil {
		log.Printf("cron menu: get job token %s for delete confirmation: %v", token, err)
		return c.Edit("Não foi possível abrir o job. Tente novamente.")
	}
	if job == nil {
		return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
	}
	text := fmt.Sprintf("Excluir o job %s?\n\nTipo: %s\nQuando: %s\nPrompt: %s\n\nEssa ação remove o job e a aprovação. Uma execução já iniciada não é cancelada.",
		job.ID, job.ScheduleType, cronJobScheduleLabel(*job), truncateTelegram(sanitizeCronMenuText(strings.TrimSpace(job.Prompt)), 200))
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
	_ = c.Respond(&telebot.CallbackResponse{})
	if !bc.isAllowedUser(c.Sender().ID) {
		return c.Edit("Permissão negada.")
	}
	parts := parseCronMenuCallbackData(c.Data())
	if len(parts) == 0 {
		return nil
	}
	action := parts[0]
	arg := ""
	if len(parts) > 1 {
		arg = parts[1]
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)

	switch action {
	case "list":
		page, _ := strconv.Atoi(arg)
		return bc.sendCronMenu(c, page, true)
	case "detail":
		return bc.sendCronJobMenuMessage(c, arg, true, "")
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
	case "review":
		if c.Chat().Type != telebot.ChatPrivate {
			return c.Edit("A revisão e a aprovação só podem ser feitas na conversa privada com o bot.")
		}
		if bc.cronReviews == nil {
			return c.Edit("Revisão indisponível no momento.")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		job, err := bc.resolveCronMenuJob(ctx, owner, arg)
		if err != nil || job == nil {
			return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
		}
		return bc.sendCronReview(c, job.ID)
	case "review_private":
		return c.Edit("Abra a conversa privada com o bot e use /cron para revisar este job.")
	case "revoke":
		if c.Chat().Type != telebot.ChatPrivate {
			return c.Edit("A revogação só pode ser feita na conversa privada com o bot.")
		}
		if bc.cronReviews == nil {
			return c.Edit("Revisão indisponível no momento.")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		job, err := bc.resolveCronMenuJob(ctx, owner, arg)
		if err != nil || job == nil {
			return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
		}
		if err := bc.cronReviews.Revoke(ctx, job.ID, owner); err != nil {
			log.Printf("cron menu: revoke job %s for owner %s: %v", job.ID, owner, err)
			return c.Edit("Aprovação não encontrada ou já removida.")
		}
		return bc.sendCronJobMenuMessage(c, arg, true, "✅ Aprovação revogada.")
	case "close":
		return c.Edit("Menu de jobs fechado.", &telebot.ReplyMarkup{})
	default:
		return nil
	}
}

func (bc *BotController) cronMenuPauseResume(c telebot.Context, owner, token string, resume bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token)
	if err != nil || job == nil {
		return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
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
	job, err := bc.resolveCronMenuJob(ctx, owner, token)
	if err != nil || job == nil {
		return bc.sendCronMenuMessage(c, 0, true, "Job não encontrado; a lista foi atualizada.")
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
		"/cron add \"0 9 * * *\" \"prompt\" [--cwd <path>] [--mcp-server <nome>] [--mcp-servers <a,b>] [--allow-memory-admin]\n" +
		"/cron once \"2026-12-09T19:00:00Z\" \"prompt\" ...\n\n" +
		"No menu, use os botões para pausar, retomar, revisar, revogar e excluir. A revisão e a revogação só funcionam na conversa privada."
	return c.Edit(text, menu)
}

func (bc *BotController) cronJobActions(c telebot.Context, job cron.CronJob) *telebot.ReplyMarkup {
	menu := &telebot.ReplyMarkup{}
	token := cronMenuToken(job.ID)
	var rows []telebot.Row
	if job.Active {
		rows = append(rows, menu.Row(menu.Data("⏸ Pausar", "cron_menu", "pause", token)))
	} else if job.ScheduleType == "cron" || job.NextRunAt != nil {
		rows = append(rows, menu.Row(menu.Data("▶️ Retomar", "cron_menu", "resume", token)))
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

func (bc *BotController) resolveCronMenuJob(ctx context.Context, owner, token string) (*cron.CronJob, error) {
	jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, owner)
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if cronMenuToken(jobs[i].ID) == token {
			job := jobs[i]
			return &job, nil
		}
	}
	return nil, nil
}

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

func cronJobButtonLabel(job cron.CronJob) string {
	state := "⏸️"
	concludedOnce := !job.Active && job.NextRunAt == nil && job.ScheduleType == "once"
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
	prompt := sanitizeCronMenuText(strings.Join(strings.Fields(job.Prompt), " "))
	label := fmt.Sprintf("%s%s %s · %s · %s", state, approval, shortRunID(job.ID), cronJobScheduleLabel(job), truncateTelegram(prompt, 28))
	return truncateTelegram(label, 60)
}

func cronJobScheduleLabel(job cron.CronJob) string {
	switch {
	case job.ScheduleType == "once" && job.NextRunAt != nil:
		return job.NextRunAt.Format("02/01 15:04")
	case job.ScheduleType == "once" && job.RunAt != nil:
		return job.RunAt.Format("02/01 15:04")
	case job.ScheduleType == "once":
		return "once"
	case job.CronExpr != "":
		return job.CronExpr
	default:
		return job.ScheduleType
	}
}

func formatCronJobDetail(job cron.CronJob) string {
	concludedOnce := !job.Active && job.NextRunAt == nil && job.ScheduleType == "once"
	status := "⏸️ pausado"
	if job.Active {
		status = "▶️ ativo"
	} else if concludedOnce {
		status = "⏹️ encerrado"
	}
	approval := "⏳ revisão pendente"
	if job.ApprovalRecorded {
		approval = "✅ revisão registrada (sujeita à validação ao executar)"
	}
	next := "—"
	if job.NextRunAt != nil {
		next = job.NextRunAt.Format("02/01/2006 15:04 MST")
	}
	last := cronStatusLabel(job.LastStatus)
	if job.LastRunAt != nil {
		last = fmt.Sprintf("%s em %s", last, job.LastRunAt.Format("02/01/2006 15:04"))
	}
	mcp := "nenhum"
	if len(job.MCPServers) > 0 {
		mcp = sanitizeCronMenuText(strings.Join(job.MCPServers, ", "))
	}
	memoryAdmin := "não"
	if job.AllowMemoryAdmin {
		memoryAdmin = "sim"
	}
	cwd := sanitizeCronMenuText(job.Cwd)
	if cwd == "" {
		cwd = "—"
	}
	prompt := truncateTelegram(sanitizeCronMenuText(strings.TrimSpace(job.Prompt)), 800)
	text := fmt.Sprintf("Job cron %s\n\nStatus: %s\nTipo: %s\nQuando: %s\nPróxima execução: %s\nÚltima execução: %s\nAprovação: %s\nMCP: %s\nMemory admin: %s\nDiretório: %s\nPrompt:\n%s",
		job.ID, status, job.ScheduleType, cronJobScheduleLabel(job), next, last, approval, mcp, memoryAdmin, cwd, prompt)
	if concludedOnce {
		text += "\n\nJob de execução única encerrado; para rodar de novo, crie um novo /cron once."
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
