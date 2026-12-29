package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/igormaneschy/aurelia/internal/cron"
)

type CronCommandService interface {
	AddRecurringJob(ctx context.Context, userID string, chatID int64, threadID int, expr, prompt, cwd, tzName string, grant cron.CapabilityGrant) (string, error)
	AddOnceJob(ctx context.Context, userID string, chatID int64, threadID int, timestamp, prompt, cwd string, grant cron.CapabilityGrant) (string, error)
	ListJobs(ctx context.Context, chatID int64) ([]cron.CronJob, error)
	ListJobsByOwner(ctx context.Context, ownerUserID string) ([]cron.CronJob, error)
	PauseJobByOwner(ctx context.Context, ownerUserID, jobID string) error
	ResumeJobByOwner(ctx context.Context, ownerUserID, jobID string) error
	DeleteJobByOwner(ctx context.Context, ownerUserID, jobID string) error
}

type CronCommandHandler struct {
	service CronCommandService
}

func NewCronCommandHandler(service CronCommandService) *CronCommandHandler {
	return &CronCommandHandler{service: service}
}

func (h *CronCommandHandler) HandleText(ctx context.Context, userID string, chatID int64, threadID int, text, tzName string) (string, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/cron") {
		return cronUsage(), nil
	}

	rest := strings.TrimSpace(strings.TrimPrefix(text, "/cron"))
	if rest == "" {
		return cronUsage(), nil
	}

	switch {
	// add/once are served by CreateCronJobFromCommand through the shared
	// confirmation flow (handleCronCreateCommand); HandleText never sees
	// them from the bot.
	case strings.HasPrefix(rest, "pause "):
		jobID := strings.TrimSpace(strings.TrimPrefix(rest, "pause"))
		if jobID == "" {
			return cronUsage(), nil
		}
		if err := h.service.PauseJobByOwner(ctx, userID, jobID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Job `%s` pausado.", jobID), nil
	case strings.HasPrefix(rest, "resume "):
		jobID := strings.TrimSpace(strings.TrimPrefix(rest, "resume"))
		if jobID == "" {
			return cronUsage(), nil
		}
		if err := h.service.ResumeJobByOwner(ctx, userID, jobID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Job `%s` retomado.", jobID), nil
	case strings.HasPrefix(rest, "del "):
		jobID := strings.TrimSpace(strings.TrimPrefix(rest, "del"))
		if jobID == "" {
			return cronUsage(), nil
		}
		if err := h.service.DeleteJobByOwner(ctx, userID, jobID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Job `%s` removido.", jobID), nil
	default:
		return cronUsage(), nil
	}
}

func cronUsage() string {
	return "Uso: /cron — menu com botões | /cron add \"<expr>\" \"<prompt>\" [--cwd <path>] [--mcp-server <servidor>[/<ferramenta>]]... [--mcp-servers <a,b>] [--allow-memory-admin] | /cron once \"<timestamp>\" \"<prompt>\" [--cwd <path>] [--mcp-server <servidor>[/<ferramenta>]]... [--mcp-servers <a,b>] [--allow-memory-admin] | /cron review <id completo> | /cron revoke <id completo>"
}

func splitCronArgs(input string) []string {
	var args []string
	var current strings.Builder
	inQuotes := false

	flush := func() {
		if current.Len() == 0 {
			return
		}
		args = append(args, current.String())
		current.Reset()
	}

	for _, r := range input {
		switch r {
		case '"':
			flush()
			inQuotes = !inQuotes
		case ' ', '\t':
			if inQuotes {
				current.WriteRune(r)
			} else {
				flush()
			}
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return args
}

func parseFlagValue(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func parseCronGrantFlags(args []string) (cron.CapabilityGrant, error) {
	var grant cron.CapabilityGrant
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--mcp-server":
			if i+1 >= len(args) {
				return grant, fmt.Errorf("--mcp-server requires a server name")
			}
			grant.MCPServers = append(grant.MCPServers, args[i+1])
			i++
		case "--mcp-servers":
			if i+1 >= len(args) {
				return grant, fmt.Errorf("--mcp-servers requires a comma-separated list")
			}
			grant.MCPServers = append(grant.MCPServers, strings.Split(args[i+1], ",")...)
			i++
		case "--allow-memory-admin":
			grant.AllowMemoryAdmin = true
		}
	}
	return grant, nil
}

// createCommand creates a recurring or one-shot job from split arguments
// (schedule, prompt, then flags). HandleText and the bot's structured
// creation path share it so both persist identically.
func (h *CronCommandHandler) createCommand(ctx context.Context, kind string, args []string, userID string, chatID int64, threadID int, tzName string) (string, error) {
	grant, err := parseCronGrantFlags(args[2:])
	if err != nil {
		return "", err
	}
	if kind == "cron" {
		return h.service.AddRecurringJob(ctx, userID, chatID, threadID, args[0], args[1], parseFlagValue(args[2:], "--cwd"), tzName, grant)
	}
	return h.service.AddOnceJob(ctx, userID, chatID, threadID, args[0], args[1], parseFlagValue(args[2:], "--cwd"), grant)
}

// CreateCronJobFromCommand creates a job from an "/cron add|once" payload
// (the text after "/cron "). It reports the created job ID so the bot can
// run the shared confirmation flow — direct approval and the buttoned
// reply in the originating thread — instead of the legacy plain-text reply.
// usage is non-empty when the payload was a usage error; job ID and usage
// are mutually exclusive.
func (h *CronCommandHandler) CreateCronJobFromCommand(ctx context.Context, payload, userID string, chatID int64, threadID int, tzName string) (string, string, error) {
	var kind, rest string
	switch {
	case strings.HasPrefix(payload, "add "):
		kind, rest = "cron", strings.TrimPrefix(payload, "add ")
	case strings.HasPrefix(payload, "once "):
		kind, rest = "once", strings.TrimPrefix(payload, "once ")
	default:
		return "", cronUsage(), nil
	}
	args := splitCronArgs(strings.TrimSpace(rest))
	if len(args) < 2 {
		return "", cronUsage(), nil
	}
	jobID, err := h.createCommand(ctx, kind, args, userID, chatID, threadID, tzName)
	if err != nil {
		if errors.Is(err, cron.ErrOneShotRunAtInPast) {
			return "", cronPastScheduleMessage, nil
		}
		return "", "", err
	}
	return jobID, "", nil
}
