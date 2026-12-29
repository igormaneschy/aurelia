package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func runCronCLI(args []string) error {
	if len(args) == 0 {
		return printCronUsage()
	}

	resolver, err := runtime.New()
	if err != nil {
		return fmt.Errorf("resolve instance root: %w", err)
	}
	if err := runtime.Bootstrap(resolver); err != nil {
		return fmt.Errorf("bootstrap instance directory: %w", err)
	}

	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		return fmt.Errorf("open cron store: %w", err)
	}
	defer func() { _ = store.Close() }()

	svc := cron.NewService(store, nil)
	ctx := context.Background()

	switch args[0] {
	case "add":
		// aurelia cron add "<cron-expr>" "<prompt>" [--chat-id <id>] [--thread-id <id>] [--owner-user-id <id>] [--cwd <path>]
		if len(args) < 3 {
			return printCronUsage()
		}
		expr := args[1]
		prompt := args[2]
		chatID := parseChatIDFlag(args[3:])
		threadID, err := parseThreadIDFlag(args[3:])
		if err != nil {
			return err
		}
		ownerUserID, err := resolveCronOwnerUserID(resolver, parseOwnerUserIDFlag(args[3:]))
		if err != nil {
			return err
		}
		cwd := parseCwdFlag(args[3:])
		grant, err := parseCapabilityGrantFlags(args[3:])
		if err != nil {
			return err
		}
		jobID, err := svc.AddRecurringJobWithActivationCard(ctx, ownerUserID, chatID, threadID, expr, prompt, cwd, "", grant)
		if err != nil {
			return err
		}
		fmt.Printf("Cron job created: %s. It awaits activation on a Telegram card; private review with /cron review %s still works.\n", jobID, jobID)
		return nil

	case "once":
		// aurelia cron once "<timestamp>" "<prompt>" [--chat-id <id>] [--thread-id <id>] [--owner-user-id <id>] [--cwd <path>]
		if len(args) < 3 {
			return printCronUsage()
		}
		timestamp := args[1]
		prompt := args[2]
		chatID := parseChatIDFlag(args[3:])
		threadID, err := parseThreadIDFlag(args[3:])
		if err != nil {
			return err
		}
		ownerUserID, err := resolveCronOwnerUserID(resolver, parseOwnerUserIDFlag(args[3:]))
		if err != nil {
			return err
		}
		cwd := parseCwdFlag(args[3:])
		grant, err := parseCapabilityGrantFlags(args[3:])
		if err != nil {
			return err
		}
		jobID, err := svc.AddOnceJobWithActivationCard(ctx, ownerUserID, chatID, threadID, timestamp, prompt, cwd, grant)
		if err != nil {
			return err
		}
		fmt.Printf("One-time job created: %s. It awaits activation on a Telegram card; private review with /cron review %s still works.\n", jobID, jobID)
		return nil

	case "list":
		chatID := parseChatIDFlag(args[1:])
		ownerUserID := parseOwnerUserIDFlag(args[1:])
		var jobs []cron.CronJob
		if ownerUserID != "" {
			jobs, err = svc.ListJobsByOwner(ctx, ownerUserID)
		} else {
			jobs, err = svc.ListJobs(ctx, chatID)
		}
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			fmt.Println("No cron jobs found.")
			return nil
		}
		for _, j := range jobs {
			schedule := j.CronExpr
			if j.ScheduleType == "once" && j.RunAt != nil {
				schedule = j.RunAt.Format("2006-01-02 15:04:05")
			}
			cwd := ""
			if j.Cwd != "" {
				cwd = fmt.Sprintf("  cwd=%s", j.Cwd)
			}
			approval := "review-pending"
			if j.ApprovalRecorded {
				approval = "review-recorded"
			}
			grant := ""
			if len(j.MCPServers) > 0 {
				grant = fmt.Sprintf("  mcp=%s", strings.Join(j.MCPServers, ","))
			}
			if j.AllowMemoryAdmin {
				grant += "  memory-admin=on"
			}
			fmt.Printf("  %s  [%s]  active=%t  approval=%s  schedule=%s%s%s  prompt=%s\n", j.ID, j.ScheduleType, j.Active, approval, schedule, cwd, grant, j.Prompt)
		}
		return nil

	case "del", "delete":
		// Scoped to the explicit --owner-user-id or the configured default owner.
		if len(args) < 2 {
			return printCronUsage()
		}
		ownerUserID, err := resolveCronOwnerUserID(resolver, parseOwnerUserIDFlag(args[2:]))
		if err != nil {
			return err
		}
		return svc.DeleteJobByOwner(ctx, ownerUserID, args[1])

	case "pause":
		// Scoped to the explicit --owner-user-id or the configured default owner.
		if len(args) < 2 {
			return printCronUsage()
		}
		ownerUserID, err := resolveCronOwnerUserID(resolver, parseOwnerUserIDFlag(args[2:]))
		if err != nil {
			return err
		}
		return svc.PauseJobByOwner(ctx, ownerUserID, args[1])

	case "resume":
		// Scoped to the explicit --owner-user-id or the configured default owner.
		if len(args) < 2 {
			return printCronUsage()
		}
		ownerUserID, err := resolveCronOwnerUserID(resolver, parseOwnerUserIDFlag(args[2:]))
		if err != nil {
			return err
		}
		return svc.ResumeJobByOwner(ctx, ownerUserID, args[1])

	default:
		return printCronUsage()
	}
}

// resolveCronOwnerUserID requires a human owner so the job can be reviewed.
// An explicit flag wins; otherwise the configured default owner is used.
// A job without an owner could never be approved and must not be created.
func resolveCronOwnerUserID(resolver *runtime.PathResolver, flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	cfg, err := config.Load(resolver)
	if err != nil {
		return "", fmt.Errorf("load config to resolve default owner: %w", err)
	}
	ownerID := cfg.DefaultOwnerUserIDOrFallback()
	if ownerID <= 0 {
		return "", fmt.Errorf("--owner-user-id is required: no default owner is configured")
	}
	return strconv.FormatInt(ownerID, 10), nil
}

func parseChatIDFlag(args []string) int64 {
	for i, a := range args {
		if a == "--chat-id" && i+1 < len(args) {
			v, _ := strconv.ParseInt(args[i+1], 10, 64)
			return v
		}
	}
	return 0
}

// parseThreadIDFlag reads --thread-id: a positive integer placement inside
// the target chat, never an authority grant. Absent means 0 (chat root).
func parseThreadIDFlag(args []string) (int, error) {
	for i, a := range args {
		if a != "--thread-id" {
			continue
		}
		if i+1 >= len(args) {
			return 0, fmt.Errorf("--thread-id requires a positive integer")
		}
		v, err := strconv.Atoi(args[i+1])
		if err != nil || v <= 0 {
			return 0, fmt.Errorf("--thread-id requires a positive integer, got %q", args[i+1])
		}
		return v, nil
	}
	return 0, nil
}

func parseOwnerUserIDFlag(args []string) string {
	for i, a := range args {
		if a == "--owner-user-id" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func parseCwdFlag(args []string) string {
	for i, a := range args {
		if a == "--cwd" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// parseCapabilityGrantFlags reads the explicit, non-profile capability grant.
// Both --mcp-server (repeatable) and --mcp-servers (comma-separated) are
// accepted so scripts and one-off commands stay readable.
func parseCapabilityGrantFlags(args []string) (cron.CapabilityGrant, error) {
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

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func printCronUsage() error {
	usage := []string{
		"Usage:",
		"  aurelia cron add \"<cron-expr>\" \"<prompt>\" [--chat-id <id>] [--thread-id <id>] [--owner-user-id <id>] [--cwd <path>] [--mcp-server <servidor>[/<ferramenta>]]... [--mcp-servers <a,b>] [--allow-memory-admin]",
		"  aurelia cron once \"<timestamp>\" \"<prompt>\" [--chat-id <id>] [--thread-id <id>] [--owner-user-id <id>] [--cwd <path>] [--mcp-server <servidor>[/<ferramenta>]]... [--mcp-servers <a,b>] [--allow-memory-admin]",
		"  aurelia cron list [--chat-id <id>] [--owner-user-id <id>]",
		"  aurelia cron del <job-id> [--owner-user-id <id>]",
		"  aurelia cron pause <job-id> [--owner-user-id <id>]",
		"  aurelia cron resume <job-id> [--owner-user-id <id>]",
		"",
		"del, pause and resume are scoped to the explicit --owner-user-id or the configured default owner.",
		"Created jobs await activation on a Telegram card; private review with /cron review <full job id> still works.",
		"--thread-id sets the delivery thread inside the target chat; it never grants approval.",
		"CLI flags cannot approve a job; jobs without recorded review do not execute.",
	}
	fmt.Println(strings.Join(usage, "\n"))
	return nil
}
