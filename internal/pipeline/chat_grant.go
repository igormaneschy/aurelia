package pipeline

import (
	"log"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/security"
)

// chatScope is the working directory and tool restrictions a chat request starts
// from. The request and the system prompt both derive from it, so the CLI is
// offered only when the granted tool list contains Bash.
type chatScope struct {
	EffectiveCwd    string   // chosen working directory, "" when none
	Cwd             string   // directory sent with the request; the bot root when none
	Allowed         []string // profile allow-list, nil when unset
	DisallowedTools []string // profile deny-list plus chat-mode denials
}

func (s *Service) chatScope(pp *profiles.PromptProfile, chatID int64, threadID int, userID int64, isPrivateChat bool) chatScope {
	effective := s.effectiveCwdForContext(pp, chatID, threadID, userID, isPrivateChat)
	scope := chatScope{EffectiveCwd: effective, Cwd: effective}
	if pp != nil {
		if len(pp.AllowedTools) > 0 {
			scope.Allowed = pp.AllowedTools
		}
		if len(pp.DisallowedTools) > 0 {
			scope.DisallowedTools = pp.DisallowedTools
		}
	}
	if effective == "" {
		scope.Cwd = s.botCwd
		scope.DisallowedTools = appendUniqueTools(scope.DisallowedTools, chatModeDisallowedTools...)
	}
	return scope
}

// logChatModeDisabled records why file tools are off for a request with no
// working directory.
func (s *Service) logChatModeDisabled(chatID int64, threadID int, effective string) {
	sessionCwd := ""
	if s.sessions != nil {
		sessionCwd = s.sessions.GetCwd(chatID, threadID)
	}
	log.Printf("chat mode: file tools disabled for chat=%d thread=%d (bindings=%v session_cwd=%q effective_cwd=%q bot_cwd=%q)",
		chatID, threadID, s.bindings != nil, sessionCwd, effective, s.botCwd)
}

// chatSecurity resolves the request's tool list and security context from its scope.
func (s *Service) chatSecurity(pp *profiles.PromptProfile, scope chatScope, chatID int64, threadID int, userID int64) ([]string, *bridge.SecurityContext) {
	capProfile := security.DefaultProfileForContext(scope.Cwd != "", false, needsWriteTools(pp))
	if pp != nil && pp.CapabilityProfile != "" {
		capProfile = security.CapabilityProfile(pp.CapabilityProfile)
	}
	secCfg := s.getSecurityConfig()
	agentName := ""
	if pp != nil {
		agentName = pp.Name
	}
	_, tools, secCtx := bridge.BuildSecurityContext(capProfile, scope.Allowed, scope.DisallowedTools,
		scope.Cwd != "", &secCfg, scope.Cwd, chatID, threadID, userID, agentName, "")
	return tools, secCtx
}

// cliGrantPath returns the daemon path a chat request may schedule with. TUI
// sessions use a synthetic chat id, so only Telegram chats can receive it.
func (s *Service) cliGrantPath(tools []string) string {
	if s.entryPoint != observability.EntryPointTelegram {
		return ""
	}
	return cronCLIGrant(tools, s.exePath)
}

// schedulingSection is the chat prompt's scheduling guidance. It names the CLI
// only when the granted tool list contains Bash; otherwise it tells the agent to
// hand scheduling to the user.
func (s *Service) schedulingSection(scope chatScope, tools []string, chatID int64, threadID int, userID int64) string {
	if cli := CronCLIInstructions(s.cliGrantPath(tools), chatID, int64(threadID), userID, scope.EffectiveCwd); cli != "" {
		return cli
	}
	return CronNoCLIGuidance()
}
