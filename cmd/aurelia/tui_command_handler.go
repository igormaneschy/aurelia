package main

import (
	"context"
	"fmt"
	"github.com/igormaneschy/aurelia/internal/pipeline"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/commandresult"
	"github.com/igormaneschy/aurelia/internal/cron"
)

// handleTUIUsage renders the live session usage and returns its structured
// payload when the caller wants one.
func handleTUIUsage(ctx context.Context, a *app, chatID int64, threadID int, userID int64) (string, *commandresult.Usage) {
	if a.bridge == nil {
		return "📊 Uso da sessão indisponível: processador não configurado.", nil
	}
	sessionFile := ""
	if a.sessions != nil {
		sessionFile = a.sessions.GetSession(chatID, threadID, userID)
	}
	if sessionFile == "" {
		return "📊 Nenhuma sessão ativa ainda. Envie uma mensagem para começar.", nil
	}

	statsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stats, err := a.bridge.GetSessionStats(statsCtx, bridge.RequestOptions{
		ChatID:   chatID,
		ThreadID: threadID,
		UserID:   userID,
		Resume:   sessionFile,
	})
	if err != nil || stats == nil {
		log.Printf("tui: usage get-session-stats failed session=%s kind=%s cause=%q", filepath.Base(sessionFile), bridge.SessionStatsKindOf(err), pipeline.RedactSessionErrorText(err, sessionFile))
		return bridge.SessionStatsMessage(err), nil
	}
	data := &commandresult.Usage{
		ContextTokens:   stats.ContextTokens,
		ContextWindow:   stats.ContextWindow,
		ContextUsagePct: stats.ContextUsagePct,
		InputTokens:     stats.InputTokens,
		OutputTokens:    stats.OutputTokens,
		CostUSD:         stats.Cost,
		AssistantMsgs:   stats.AssistantMessages,
		TotalMessages:   stats.TotalMessages,
	}
	return formatTUIUsage(stats), data
}

func formatTUIUsage(stats *bridge.SessionStats) string {
	if stats == nil {
		return "📊 Não consegui ler o uso da sessão agora. Tente novamente em instantes."
	}
	lines := []string{"**Uso da sessão**\n"}
	switch {
	case stats.ContextWindow > 0:
		lines = append(lines, fmt.Sprintf("🧠 Contexto: **%s / %s tokens** (%.0f%% da janela)",
			formatCommandTokenCount(int64(stats.ContextTokens)), formatCommandTokenCount(int64(stats.ContextWindow)), stats.ContextUsagePct))
	case stats.ContextUsagePct > 0:
		lines = append(lines, fmt.Sprintf("🧠 Contexto: **%.0f%%** da janela do modelo", stats.ContextUsagePct))
	default:
		lines = append(lines, "🧠 Contexto: indisponível nesta janela")
	}
	lines = append(lines, fmt.Sprintf("💵 Custo acumulado: **$%.4f** · Respostas: **%d** · Mensagens: **%d**",
		stats.Cost, stats.AssistantMessages, stats.TotalMessages))
	lines = append(lines, fmt.Sprintf("📊 Billing: in **%s** · out **%s** tokens",
		formatCommandTokenCount(int64(stats.InputTokens)), formatCommandTokenCount(int64(stats.OutputTokens))))
	return strings.Join(lines, "\n")
}

func formatCommandTokenCount(n int64) string {
	if n < 0 {
		n = 0
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fm", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	}
	return strconv.FormatInt(n, 10)
}

// handleTUICron handles /cron list, review, pause, resume and del with owner
// scoping. Creation remains a text command on the Telegram surface.
func handleTUICron(ctx context.Context, a *app, userID int64, text string) (string, string, any) {
	if a.cronStore == nil {
		return "❌ Cron indisponível neste daemon.", "cron_action", nil
	}
	service := cron.NewService(a.cronStore, nil)
	owner := strconv.FormatInt(userID, 10)
	args := strings.TrimSpace(strings.TrimPrefix(text, "/cron"))
	fields := strings.Fields(args)
	action := "list"
	if len(fields) > 0 {
		action = strings.ToLower(fields[0])
	}

	switch action {
	case "list", "":
		jobs, err := service.ListJobsByOwner(ctx, owner)
		if err != nil {
			return fmt.Sprintf("❌ Erro ao listar jobs: %v", err), "cron_list", nil
		}
		payload := commandresult.CronList{Jobs: make([]commandresult.CronJob, 0, len(jobs))}
		lines := []string{fmt.Sprintf("**Cron jobs** (%d)\n", len(jobs))}
		if len(jobs) == 0 {
			lines = append(lines, "Nenhum job agendado.")
		}
		for _, job := range jobs {
			info := cronJobInfo(job)
			payload.Jobs = append(payload.Jobs, info)
			status := "active"
			if !job.Active {
				status = "paused"
			}
			lines = append(lines, fmt.Sprintf("• `%s` · %s · %s · %s", job.ID, cronSchedule(job), status, truncatePrompt(job.Prompt)))
		}
		return strings.Join(lines, "\n"), "cron_list", payload

	case "review":
		if len(fields) < 2 {
			return "Uso: /cron review <id>", "cron_action", nil
		}
		job, err := resolveOwnedCronJob(ctx, a, owner, fields[1])
		if err != nil {
			return fmt.Sprintf("❌ %v", err), "cron_action", nil
		}
		info := cronJobInfo(*job)
		lines := []string{
			fmt.Sprintf("**Cron job `%s`**", job.ID),
			fmt.Sprintf("Schedule: `%s`", cronSchedule(*job)),
			fmt.Sprintf("Prompt: %s", job.Prompt),
			fmt.Sprintf("CWD: `%s`", job.Cwd),
			fmt.Sprintf("Ativo: %v · Último estado: %s", job.Active, job.LastStatus),
		}
		return strings.Join(lines, "\n"), "cron_review", commandresult.CronReview{Job: info}

	case "pause", "resume", "del", "delete":
		if len(fields) < 2 {
			return fmt.Sprintf("Uso: /cron %s <id>", action), "cron_action", nil
		}
		jobID, err := a.cronStore.ResolveJobIDForOwner(ctx, owner, fields[1])
		if err != nil {
			return fmt.Sprintf("❌ Job não encontrado: %v", err), "cron_action", nil
		}
		switch action {
		case "pause":
			err = service.PauseJobByOwner(ctx, owner, jobID)
		case "resume":
			err = service.ResumeJobByOwner(ctx, owner, jobID)
		default:
			err = service.DeleteJobByOwner(ctx, owner, jobID)
		}
		if err != nil {
			return fmt.Sprintf("❌ Operação falhou: %v", err), "cron_action", nil
		}
		return fmt.Sprintf("✅ Job `%s` atualizado (%s).", jobID, action), "cron_action", nil

	default:
		return "Uso: /cron list | review <id> | pause <id> | resume <id> | del <id>", "cron_action", nil
	}
}

func resolveOwnedCronJob(ctx context.Context, a *app, owner, prefix string) (*cron.CronJob, error) {
	jobID, err := a.cronStore.ResolveJobIDForOwner(ctx, owner, prefix)
	if err != nil {
		return nil, fmt.Errorf("job não encontrado")
	}
	job, err := a.cronStore.GetJobByOwnerAndID(ctx, owner, jobID)
	if err != nil || job == nil {
		return nil, fmt.Errorf("job não encontrado")
	}
	return job, nil
}

func cronJobInfo(job cron.CronJob) commandresult.CronJob {
	info := commandresult.CronJob{
		ID:               job.ID,
		Schedule:         cronSchedule(job),
		Prompt:           job.Prompt,
		CWD:              job.Cwd,
		Active:           job.Active,
		LastStatus:       job.LastStatus,
		ApprovalRecorded: job.ApprovalRecorded,
	}
	if job.NextRunAt != nil {
		info.NextRunAt = job.NextRunAt.Format(time.RFC3339)
	}
	return info
}

func cronSchedule(job cron.CronJob) string {
	if job.ScheduleType == "once" && job.RunAt != nil {
		return "once " + job.RunAt.Format(time.RFC3339)
	}
	return job.CronExpr
}

func truncatePrompt(prompt string) string {
	prompt = strings.TrimSpace(strings.ReplaceAll(prompt, "\n", " "))
	if len(prompt) > 80 {
		return prompt[:77] + "..."
	}
	return prompt
}
