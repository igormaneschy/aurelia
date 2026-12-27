package pipeline

import (
	"fmt"
	"slices"
	"strings"
)

// CronCLIInstructions returns the scheduling section for a request granted the
// daemon CLI. The text grants nothing: the bridge allows only the add and once
// shapes shown here, for the daemon path it was given. It is empty without a
// daemon path or a chat, because the bridge requires --chat-id.
func CronCLIInstructions(exePath string, chatID, threadID, ownerUserID int64, cwd string) string {
	if exePath == "" || chatID == 0 {
		return ""
	}
	flags := fmt.Sprintf("--chat-id %d", chatID)
	if threadID > 0 {
		flags += fmt.Sprintf(" --thread-id %d", threadID)
	}
	if ownerUserID > 0 {
		flags += fmt.Sprintf(" --owner-user-id %d", ownerUserID)
	}
	if cronCLICwdSafe(cwd) {
		flags += fmt.Sprintf(" --cwd \"%s\"", cwd)
	}
	return fmt.Sprintf(`## Scheduling Tasks

To schedule a job, run exactly one of these commands with Bash and nothing else:

- Recurring: "%[1]s" cron add "<cron-expr>" "<prompt>" %[2]s
- One-time: "%[1]s" cron once "<ISO-timestamp>" "<prompt>" %[2]s

Quote the expression and the prompt with double or single quotes. Inside them, do not use $, backticks or backslashes, and keep each command on one line. Write the prompt as plain text describing the action. A new job stays pending until the user taps Ativar on its card in this chat, so tell the user it is pending.`, exePath, flags)
}

// CronNoCLIGuidance tells an interactive agent that it cannot schedule in this
// session and which request to hand to the user, instead of promising a job.
func CronNoCLIGuidance() string {
	return `## Scheduling Tasks

This session cannot schedule jobs: Bash or the daemon's scheduler is not available here. Do not promise a scheduled job. Tell the user to ask in a Telegram chat with the bot, for example: "agenda todo dia às 9h revisar emails".`
}

// cronCLICwdSafe reports whether cwd can be quoted as --cwd. It mirrors the
// bridge matcher: an absolute path with no dot-dot segment and none of the
// characters the matcher refuses. A directory it rejects is left out of the
// prompt rather than quoted into a command the bridge would refuse.
func cronCLICwdSafe(cwd string) bool {
	if !strings.HasPrefix(cwd, "/") || slices.Contains(strings.Split(cwd, "/"), "..") || strings.ContainsAny(cwd, "\"$`\\") {
		return false
	}
	for _, r := range cwd {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// cronCLIGrant returns the daemon path the bridge may use for scheduling, or ""
// when the request cannot run Bash.
func cronCLIGrant(tools []string, exePath string) string {
	if !slices.Contains(tools, "Bash") {
		return ""
	}
	return exePath
}
