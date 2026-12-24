package telegram

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
)

// CommandType identifies a system command that can be handled locally without LLM.
type CommandType int

const (
	CmdCronCreate CommandType = iota
	CmdCronList
	CmdCronCancel
	CmdSessionReset
	CmdStatus
	CmdListAgents
	CmdListModels
	CmdSetModel
	CmdRefreshModels
	CmdMemoryStatus
	CmdMemoryCheckpoint
	CmdUsers
	CmdForgetMe
	CmdDebugLast
	CmdDebugRun
	CmdDebugErrors
	CmdSetMode
	CmdExplainProfile // Phase 2: /mode explain <name>, /agents explain <name>
	CmdRecoverDelivery
)

// MatchedCommand represents a message that was identified as a system command.
type MatchedCommand struct {
	Type CommandType
	Text string // original message text
}

// commandRule defines a pattern for matching a command.
type commandRule struct {
	cmdType CommandType
	phrases []string // phrase matches (checked in order)
	exact   bool     // if true, the entire message must equal one of the phrases
}

// commandPhrases are normalized (lowercase, accent-stripped) at init time so
// MatchCommand can do a single accent-strip on the input and compare.
var commandRules = []commandRule{
	// cron_list (check before cron_create to avoid "lista agendamentos" matching create)
	{CmdCronList, []string{
		"meus agendamentos",
		"o que ta agendado",
		"lista agendamentos", "listar agendamentos",
	}, false},
	// cron_cancel (check before cron_create to avoid "cancela" partial matching)
	{CmdCronCancel, []string{
		"cancela o agendamento", "cancela agendamento", "cancelar agendamento",
		"cancele o agendamento", "cancele agendamento",
		"remove o agendamento", "remove agendamento",
		"remove o lembrete", "remove lembrete", "remover lembrete",
		"desativa agendamento", "desativar agendamento",
		"exclui agendamento", "excluir agendamento",
		"deleta agendamento", "deletar agendamento",
		"apaga agendamento", "apagar agendamento",
	}, false},
	// explain_profile — /mode explain <name> and /agents explain <name>.
	// Keep before the generic /mode rule.
	{CmdExplainProfile, []string{
		"/mode explain ", "/modo explain ", "/perfil explain ",
		"/agents explain ",
	}, false},
	// mode_set — slash commands use substring match; natural language uses exact
	{CmdSetMode, []string{
		"/mode ", "/modo ", "/perfil ",
	}, false},
	// mode_set_exact — natural-language mode commands must be exact (no "modo devops" false positive)
	{CmdSetMode, []string{
		"modo dev", "modo desenvolvedor", "modo developer",
		"modo pesquisa", "modo pesquisador", "modo researcher",
		"modo geral",
		"perfil dev", "perfil developer", "perfil desenvolvedor",
		"perfil pesquisa", "perfil pesquisador", "perfil researcher",
		"perfil geral",
	}, true},
	// mode_query (exact match)
	{CmdSetMode, []string{
		"/mode",
		"qual meu modo", "qual o meu modo",
		"meu modo atual",
		"qual meu perfil", "qual o meu perfil",
		"meu perfil atual",
	}, true},
	// cron_create
	{CmdCronCreate, []string{
		"agenda ", "agendar ", "agende ",
		"cria um lembrete", "cria um agendamento", "criar lembrete", "criar agendamento",
		"crie um lembrete", "crie um agendamento",
		"me lembra ", "me lembre ",
	}, false},
	// session_reset ("reset" is exact-only but other phrases use substring)
	{CmdSessionReset, []string{
		"nova conversa",
		"limpa o contexto", "limpar contexto", "limpa contexto",
		"comeca de novo",
	}, false},
	{CmdSessionReset, []string{
		"reset",
	}, true},
	// status (exact match only — "status" is too common as a word)
	{CmdStatus, []string{
		"status",
		"ta funcionando",
	}, true},
	// recover_delivery — explicit recovery of an incomplete Telegram delivery.
	{CmdRecoverDelivery, []string{
		"/recuperar confirmar", "/recover confirm", "/reenviar confirmar",
		"confirmar reenvio", "reenviar mesmo assim",
	}, true},
	{CmdRecoverDelivery, []string{
		"/recuperar", "/recover",
		"recuperar entrega", "recuperar a entrega",
		"reenviar pendentes", "retomar entrega", "retomar a entrega",
	}, false},
	// list_agents — exact-only per Prompt Profiles spec §9.2 acceptance 6
	{CmdListAgents, []string{
		"quais agents", "quais perfis",
		"lista agents", "lista perfis",
		"listar agents", "listar perfis",
		"meus agents", "meus perfis",
	}, true},
	// list_models
	{CmdListModels, []string{
		"quais modelos", "lista modelos", "listar modelos",
		"quais provedores", "lista provedores", "listar provedores",
	}, false},
	// set_model
	{CmdSetModel, []string{
		"muda modelo", "mudar modelo", "troca modelo", "trocar modelo",
		"escolhe modelo", "seleciona modelo",
		"/model ",
	}, false},
	// refresh_models — natural-language alias for /model refresh.
	// Substring match keeps "atualiza a lista de modelos" and variants working.
	{CmdRefreshModels, []string{
		"atualiza modelos", "atualizar modelos", "atualiza a lista",
		"refresh modelos", "recarregar modelos",
	}, false},
	// memory_status
	{CmdMemoryStatus, []string{
		"memory status",
		"status memoria", "status da memoria",
	}, true},
	// memory_checkpoint
	{CmdMemoryCheckpoint, []string{
		"memory checkpoint",
		"checkpoint memoria", "checkpoint de memoria",
	}, false},
	// users (owner only)
	{CmdUsers, []string{
		"users", "usuarios", "lista usuarios", "lista usuários",
	}, true},
	// forget_me
	{CmdForgetMe, []string{
		"forget-me", "forget me", "apagar meus dados",
		"deletar meus dados", "esquecer",
	}, true},
	// debug_last (exact match only)
	{CmdDebugLast, []string{
		"/debug last",
		"ultima execucao", "última execução", "debug status",
	}, true},
	// debug_run (starts with prefix — handled in handler)
	{CmdDebugRun, []string{
		"/debug run",
	}, false},
	// debug_errors
	{CmdDebugErrors, []string{
		"/debug errors",
		"ultimos erros", "últimos erros", "debug erros",
	}, true},
}

// accentReplacer maps common Portuguese diacritics to ASCII. Shared with the
// concurrent-message classifier so command matching and intent detection use
// the same normalization.
var accentReplacer = strings.NewReplacer(
	"á", "a", "à", "a", "ã", "a", "â", "a",
	"é", "e", "ê", "e",
	"í", "i",
	"ó", "o", "ô", "o", "õ", "o",
	"ú", "u",
	"ç", "c",
)

func stripAccents(s string) string {
	return accentReplacer.Replace(s)
}

// slashBotMentionRE matches a slash command followed by an @botname mention
// (e.g., "/mode@ManeDev_bot"). Telegram clients append this in group and
// topic chats to disambiguate which bot should handle the command. We strip
// it before command matching so the same rules work in private and group
// contexts. Only strips mentions of slash commands — leaves other @mentions
// in the text untouched.
var slashBotMentionRE = regexp.MustCompile(`^(/[A-Za-z0-9_]+)@[A-Za-z0-9_]+`)

// stripBotMention removes an optional @botname suffix from a slash command
// at the start of text. Returns text unchanged when no match.
func stripBotMention(text string) string {
	return slashBotMentionRE.ReplaceAllString(text, "$1")
}

// MatchCommand checks if a message is a system command. Returns nil if no match.
// Uses keyword matching with a narrative-context heuristic to avoid false positives.
// Diacritics are stripped so "começa de novo" and "comeca de novo" match equally.
// A leading @botname suffix on slash commands is stripped so the same rules
// apply in private chats and in group/topic chats (where Telegram appends
// "@ManeDev_bot" to disambiguate the target bot).
func MatchCommand(text string) *MatchedCommand {
	lower := stripAccents(strings.ToLower(strings.TrimSpace(text)))
	lower = stripBotMention(lower)
	if lower == "" {
		return nil
	}

	for _, rule := range commandRules {
		for _, phrase := range rule.phrases {
			if rule.exact {
				// Strip trailing punctuation for exact match comparison
				cleaned := strings.TrimRightFunc(lower, func(r rune) bool {
					return unicode.IsPunct(r) || unicode.IsSpace(r)
				})
				if cleaned == phrase {
					return &MatchedCommand{Type: rule.cmdType, Text: text}
				}
				continue
			}

			idx := strings.Index(lower, phrase)
			if idx < 0 {
				continue
			}
			// Anti-false-positive: if the phrase is not at the start,
			// check if the preceding text looks like narrative context.
			if idx > 0 && looksNarrative(lower[:idx]) {
				continue
			}
			return &MatchedCommand{Type: rule.cmdType, Text: text}
		}
	}
	return nil
}

// looksNarrative returns true if the prefix text suggests the keyword appears
// inside a narrative sentence rather than as a command. We check if there are
// word characters before the keyword (excluding small connectors like "me", "um").
func looksNarrative(prefix string) bool {
	trimmed := strings.TrimRightFunc(prefix, unicode.IsSpace)
	if trimmed == "" {
		return false
	}

	// Count significant words (3+ chars) in the prefix
	words := strings.Fields(trimmed)
	significant := 0
	for _, w := range words {
		if len(w) >= 3 {
			significant++
		}
	}

	// If there are 2+ significant words before the keyword, it's likely narrative.
	// "ontem eu tentei agendar" → 3 significant words → narrative
	// "me lembra" → 0 significant words (only "me") → not narrative
	return significant >= 2
}

// handleCommand dispatches a matched command to the appropriate handler.
// Returns nil if the command was handled (response sent to Telegram).
func (bc *BotController) handleCommand(c telebot.Context, cmd *MatchedCommand) error {
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	log.Printf("command: type=%d chat=%d thread=%d user=%d len=%d", cmd.Type, chatID, threadID, userID, len(cmd.Text))
	defer bc.confirmMessage(c.Message())

	reply, ok, err := bc.dispatchCommand(c, cmd, chatID, threadID, userID)
	if !ok {
		return fmt.Errorf("unknown command type: %d", cmd.Type)
	}
	if err != nil {
		log.Printf("command error: type=%d err=%v", cmd.Type, pipelinepkg.RedactSecrets(err.Error()))
		return SendErrorWithThread(bc.bot, c.Chat(), redactedCommandErrorText(err), threadID)
	}
	if reply == "" {
		// The handler sent its own reply (e.g. the cron creation
		// confirmation with buttons); nothing more to send.
		return nil
	}
	return SendTextReplyWithThread(bc.bot, c.Chat(), reply, threadID)
}

// redactedCommandErrorText formats a command dispatch error for the user with
// the same credential redaction applied to the log, preserving the wrapped
// cause in the visible message.
func redactedCommandErrorText(err error) string {
	return pipelinepkg.RedactSecrets(fmt.Sprintf("Erro ao executar comando: %v", err))
}

// dispatchCommand routes a matched command to the domain dispatcher that
// claims its type. ok=false means no dispatcher claims the type; handleCommand
// then keeps the original unknown-command behavior (error without send).
func (bc *BotController) dispatchCommand(c telebot.Context, cmd *MatchedCommand, chatID int64, threadID int, userID int64) (string, bool, error) {
	if reply, ok, err := bc.dispatchSchedulingCommands(c, cmd, chatID, threadID, userID); ok {
		return reply, ok, err
	}
	if reply, ok, err := bc.dispatchModelsProfilesCommands(c, cmd); ok {
		return reply, ok, err
	}
	if reply, ok, err := bc.dispatchStatusMemoryCommands(c, cmd, chatID, threadID, userID); ok {
		return reply, ok, err
	}
	if reply, ok, err := bc.dispatchUsersDebugCommands(c, cmd, chatID, threadID); ok {
		return reply, ok, err
	}
	if cmd.Type == CmdRecoverDelivery {
		reply, err := bc.cmdRecoverDelivery(chatID, threadID, userID, cmd.Text)
		return reply, true, err
	}
	return "", false, nil
}

// dispatchSchedulingCommands handles the session reset and cron commands.
func (bc *BotController) dispatchSchedulingCommands(c telebot.Context, cmd *MatchedCommand, chatID int64, threadID int, userID int64) (string, bool, error) {
	switch cmd.Type {
	case CmdSessionReset:
		reply, err := bc.cmdSessionReset(chatID, threadID, userID, c.Chat().Type == telebot.ChatPrivate)
		return reply, true, err
	case CmdCronList:
		// The menu owns listing now: sendCronMenu sends exactly one
		// reply; the empty return keeps the caller's send-once guard
		// from double-sending.
		return "", true, bc.sendCronMenu(c, 0, false)
	case CmdCronCancel:
		reply, err := bc.cmdCronCancel(chatID, threadID, userID, cmd.Text)
		return reply, true, err
	case CmdCronCreate:
		reply, err := bc.cmdCronCreate(c, cmd.Text, cronRequestIsDirect(c))
		return reply, true, err
	}
	return "", false, nil
}

// dispatchModelsProfilesCommands handles agents/models listing, selection and
// mode/profile commands. Owner guards run before handler effects, exactly as
// in the original dispatch switch.
func (bc *BotController) dispatchModelsProfilesCommands(c telebot.Context, cmd *MatchedCommand) (string, bool, error) {
	switch cmd.Type {
	case CmdListAgents:
		reply, err := bc.cmdListAgents(c)
		return reply, true, err
	case CmdListModels:
		reply, err := bc.cmdListModels()
		return reply, true, err
	case CmdSetModel:
		if !bc.isOwner(c) {
			return "Permissão negada. Apenas o owner pode trocar o modelo.", true, nil
		}
		reply, err := bc.cmdSetModel(c, cmd.Text)
		return reply, true, err
	case CmdRefreshModels:
		if !bc.isOwner(c) {
			return "Permissão negada. Apenas o owner pode atualizar a lista de modelos.", true, nil
		}
		reply, err := bc.cmdRefreshModels()
		return reply, true, err
	case CmdSetMode:
		reply, err := bc.cmdSetMode(c, cmd.Text)
		return reply, true, err
	case CmdExplainProfile:
		reply, err := bc.cmdExplainProfile(c, cmd.Text)
		return reply, true, err
	}
	return "", false, nil
}

// dispatchStatusMemoryCommands handles the status and memory commands.
func (bc *BotController) dispatchStatusMemoryCommands(c telebot.Context, cmd *MatchedCommand, chatID int64, threadID int, userID int64) (string, bool, error) {
	switch cmd.Type {
	case CmdStatus:
		reply, err := bc.cmdStatus(chatID, threadID, userID, c.Chat().Type == telebot.ChatPrivate)
		return reply, true, err
	case CmdMemoryStatus:
		reply, err := bc.cmdMemoryStatus(chatID, threadID, userID, c.Chat().Type == telebot.ChatPrivate)
		return reply, true, err
	case CmdMemoryCheckpoint:
		reply, err := bc.cmdMemoryCheckpoint(chatID, threadID, userID, c.Chat().Type == telebot.ChatPrivate, cmd.Text)
		return reply, true, err
	}
	return "", false, nil
}

// dispatchUsersDebugCommands handles the users and owner-only debug commands.
// The owner guard runs before the handler effect for every debug command.
func (bc *BotController) dispatchUsersDebugCommands(c telebot.Context, cmd *MatchedCommand, chatID int64, threadID int) (string, bool, error) {
	switch cmd.Type {
	case CmdUsers:
		reply, err := bc.cmdUsers(c)
		return reply, true, err
	case CmdForgetMe:
		reply, err := bc.cmdForgetMe(c)
		return reply, true, err
	case CmdDebugLast:
		if !bc.isOwner(c) {
			return "Permissão negada. Comando apenas para o owner.", true, nil
		}
		reply, err := bc.cmdDebugLast(chatID, threadID)
		return reply, true, err
	case CmdDebugRun:
		if !bc.isOwner(c) {
			return "Permissão negada. Comando apenas para o owner.", true, nil
		}
		reply, err := bc.cmdDebugRun(chatID, threadID, cmd.Text)
		return reply, true, err
	case CmdDebugErrors:
		if !bc.isOwner(c) {
			return "Permissão negada. Comando apenas para o owner.", true, nil
		}
		reply, err := bc.cmdDebugErrors()
		return reply, true, err
	}
	return "", false, nil
}
