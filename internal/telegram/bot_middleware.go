package telegram

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
)

func (bc *BotController) whitelistMiddleware() telebot.MiddlewareFunc {
	return func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			sender := c.Sender()
			chat := c.Chat()

			switch chat.Type {
			case telebot.ChatPrivate:
				if sender != nil && bc.isAllowedUser(sender.ID) {
					return next(c)
				}
			case telebot.ChatGroup, telebot.ChatSuperGroup:
				// Require both: group on allowlist AND sender on user allowlist.
				// Group-only check would let any group member talk to the bot,
				// including users added after the group was whitelisted.
				if sender != nil && bc.isAllowedGroup(chat.ID) && bc.isAllowedUser(sender.ID) {
					return next(c)
				}
			}

			log.Printf("blocked unauthorized access: user=%d chat=%d type=%q\n",
				safeSenderID(sender), chat.ID, chat.Type)
			return nil
		}
	}
}

func safeSenderID(u *telebot.User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}

func (bc *BotController) registerContentRoutes() {
	bc.bot.Handle("/help", bc.handleHelpCommand)
	bc.bot.Handle("/cwd", bc.handleCwdCommand)
	bc.bot.Handle("/topic", bc.handleTopicCommand)
	bc.bot.Handle("/group", bc.handleGroupCommand)
	bc.bot.Handle("/reset", bc.handleResetCommand)
	bc.bot.Handle("/new", bc.handleResetCommand)
	bc.bot.Handle("/compact", bc.handleResetCommand)
	bc.bot.Handle("/usage", bc.handleUsageCommand)
	bc.bot.Handle("/stop", bc.handleStopCommand)
	bc.bot.Handle("/status", bc.handleStatusCommand)
	bc.bot.Handle("/cron", bc.handleCronCommand)
	bc.bot.Handle("/agents", bc.handleAgentsCommand)
	bc.bot.Handle("/memory", bc.handleMemoryCommand)
	bc.bot.Handle("/model", bc.handleModelCommand)
	// /mode and /modo must be registered as slash handlers so the telebot
	// dispatcher strips the @botname suffix that Telegram adds in groups
	// and topics ("/mode@ManeDev_bot developer" → command="/mode",
	// payload="developer"). Without this, the message falls through to
	// OnText → MatchCommand, which only knows the bare phrase and
	// silently fails in group/topic chats. See live bug report 2026-06-02.
	bc.bot.Handle("/mode", bc.handleModeCommand)
	bc.bot.Handle("/modo", bc.handleModeCommand)
	bc.bot.Handle("/users", bc.handleUsersCommand)
	bc.bot.Handle("/forgetme", bc.handleForgetMeCommand)
	bc.bot.Handle("\fforget_me_confirm", bc.handleForgetMeConfirm)
	bc.bot.Handle("\fforget_me_cancel", bc.handleForgetMeCancel)
	bc.bot.Handle("\fcron_approve", bc.handleCronApproval)
	bc.bot.Handle("\fcron_menu", bc.handleCronMenuCallback)
	bc.bot.Handle(telebot.OnCallback, bc.handleModelCallback)
	bc.bot.Handle(telebot.OnTopicCreated, bc.handleTopicCreated)
	bc.bot.Handle(telebot.OnText, bc.handleText)
	bc.bot.Handle(telebot.OnPhoto, bc.handlePhoto)
	bc.bot.Handle(telebot.OnDocument, bc.handleDocument)
	bc.bot.Handle(telebot.OnVoice, bc.handleVoice)
	bc.bot.Handle(telebot.OnAudio, bc.handleVoice)
}

func (bc *BotController) registerSlashMenu() {
	if bc.offline {
		return
	}
	if err := bc.bot.SetCommands(slashMenuCommands()); err != nil {
		log.Printf("Failed to set bot commands: %v", err)
	}
}

// slashMenuCommands returns the Telegram slash-menu command list. Extracted
// from registerSlashMenu so tests can verify the list without a live bot.
func slashMenuCommands() []telebot.Command {
	return []telebot.Command{
		{Text: "new", Description: "Nova sessão (limpa contexto)"},
		{Text: "reset", Description: "Nova sessão (igual a /new)"},
		{Text: "usage", Description: "Ver uso de tokens da sessão"},
		{Text: "status", Description: "Ver estado atual da Aurelia"},
		{Text: "cwd", Description: "Definir diretório de trabalho"},
		{Text: "topic", Description: "Isolar este tópico em um projeto de memória"},
		{Text: "group", Description: "Criar o projeto base do grupo"},
		{Text: "cron", Description: "Gerenciar agendamentos"},
		{Text: "agents", Description: "Listar agentes disponíveis + modo ativo"},
		{Text: "memory", Description: "Ver status da memória e criar checkpoints"},
		{Text: "model", Description: "Ver/trocar modelo ativo"},
		{Text: "mode", Description: "Trocar/consultar modo (developer/researcher/general)"},
		{Text: "stop", Description: "Interromper processamento ativo (preserva sessão)"},
		{Text: "users", Description: "Listar usuários autorizados (owner)"},
		{Text: "forgetme", Description: "Apagar meus dados e recomeçar"},
		{Text: "help", Description: "Mostrar comandos disponíveis"},
	}
}

func (bc *BotController) handleHelpCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	return SendTextWithThread(bc.bot, c.Chat(), helpMessage(), c.Message().ThreadID)
}

func helpMessage() string {
	return "Comandos disponíveis:\n\n" +
		"/new, /reset — Nova sessão (limpa contexto, cancela o que estiver em andamento)\n" +
		"/stop — Interromper processamento ativo (preserva sessão)\n" +
		"/usage — Ver uso de tokens da sessão\n" +
		"/status — Ver estado atual + trabalho ativo + fila\n" +
		"/cwd <path> — Definir diretório de trabalho (tópicos herdam do grupo)\n" +
		"/group init <slug> — Criar o projeto base do grupo (General)\n" +
		"/topic init <slug> — Isolar este tópico em um projeto de memória\n" +
		"/cron — Menu de agendamentos com botões\n" +
		"/agents — Listar perfis de Prompt disponíveis\n" +
		"/mode <perfil> — Definir perfil padrão (ex: developer, researcher)\n" +
		"/memory — Ver status da memória e criar checkpoints\n" +
		"/model — Ver/trocar modelo ativo\n" +
		"/help — Mostrar esta mensagem\n\n" +
		"---\n\n" +
		"💡 Prompt Profiles — como a Aurelia empacota seu pedido:\n" +
		"• /mode <perfil> — define o perfil padrão para suas conversas\n" +
		"• @perfil <pedido> — usa um perfil só nesta mensagem (ex: @researcher)\n" +
		"• /agents — lista todos os perfis disponíveis\n\n" +
		"💡 Também entendo comandos naturais:\n" +
		"• \"agenda todo dia às 9h revisar emails\"\n" +
		"• \"muda modelo para claude-sonnet\"\n" +
		"• \"limpa o contexto\"\n" +
		"• \"quais modelos\"\n\n" +
		"🛑 Enquanto eu processo, você pode:\n" +
		"• \"para\" / \"cancela\" — interrompe o pedido atual\n" +
		"• \"na verdade...\" / \"corrigindo\" — substitui pelo novo pedido\n" +
		"• \"conseguiu?\" / \"status\" — pergunta sem entrar na fila\n" +
		"• outras mensagens entram na fila e rodam depois\n\n" +
		"Ou simplesmente envie uma mensagem e eu respondo."
}

func (bc *BotController) handleAgentsCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	if payload := strings.TrimSpace(c.Message().Payload); strings.HasPrefix(strings.ToLower(payload), "explain ") {
		reply, err := bc.cmdExplainProfile(c, "/agents "+payload)
		if err != nil {
			return err
		}
		return SendTextWithThread(bc.bot, c.Chat(), reply, c.Message().ThreadID)
	}

	// Delegate to cmdListAgents so the slash command returns the same
	// output as the natural-language path ("lista agents" / "quais agents"):
	// markdown formatting + the active mode section, in addition to thread
	// routing. Keep the "Crie arquivos .md ..." hint for the empty case.
	reply, err := bc.cmdListAgents(c)
	if err != nil {
		return err
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, c.Message().ThreadID)
}

// handleModeCommand serves the /mode and /modo slash commands. Telebot has
// already stripped the @botname suffix and extracted the payload, so we
// rebuild the text in the canonical "/mode <target>" form and delegate to
// cmdSetMode — same code path as the natural-language "modo dev" /
// "qual meu modo" commands. Thread-safe reply routing.
func (bc *BotController) handleModeCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	text := "/mode"
	if p := strings.TrimSpace(c.Message().Payload); p != "" {
		text = "/mode " + p
	}
	var reply string
	var err error
	if strings.HasPrefix(stripAccents(strings.ToLower(text)), "/mode explain ") {
		reply, err = bc.cmdExplainProfile(c, text)
	} else {
		reply, err = bc.cmdSetMode(c, text)
	}
	if err != nil {
		return err
	}
	if reply == "" {
		return nil
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, c.Message().ThreadID)
}

func (bc *BotController) handleCwdCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	args := strings.TrimSpace(c.Message().Payload)

	if args == "" {
		// Build resolution chain status
		topicCwd := ""
		if threadID > 0 {
			topicCwd = bc.currentCwd(chatID, threadID)
		}
		groupCwd := bc.currentCwd(chatID, 0)
		defaultCwd := bc.botCwd

		// Determine agent cwd if an agent is active
		agentCwd := ""
		text := c.Message().Text
		if bc.agents != nil {
			if agent := bc.agents.Route(text); agent != nil && agent.Cwd != "" {
				agentCwd = agent.Cwd
			}
		}

		// Show known project bindings from other chats when available
		var known []projectbinding.ProjectBinding
		if userID := safeSenderID(c.Sender()); userID > 0 && bc.bindings != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var err error
			known, err = bc.bindings.ListByUser(ctx, userID, 5)
			if err != nil {
				log.Printf("cwd: listKnownProjects error: %v", err)
				known = nil
			}
		}

		status := buildCwdStatusText(defaultCwd, groupCwd, topicCwd, agentCwd, threadID, known)
		return SendTextWithThread(bc.bot, c.Chat(), status, threadID)
	}

	userID := safeSenderID(c.Sender())
	isPrivateChat := c.Chat().Type == telebot.ChatPrivate

	if clearThreadID, clear, err := cwdClearThread(args, threadID); err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	} else if clear {
		oldCwd := bc.currentCwdForContext(chatID, clearThreadID, userID, isPrivateChat)
		if err := bc.clearCurrentCwd(chatID, clearThreadID); err != nil {
			return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
		}
		newCwd := bc.currentCwdForContext(chatID, clearThreadID, userID, isPrivateChat)
		bc.resetSessionOnProjectChange(chatID, clearThreadID, userID, oldCwd, newCwd)
		msg := "✅ Binding de projeto removido deste tópico."
		if clearThreadID == 0 {
			msg = "✅ Binding de projeto removido do grupo."
		}
		return SendTextWithThread(bc.bot, c.Chat(), msg, threadID)
	}

	// Parse scope flag before setting
	target, err := parseCwdSetTarget(args, threadID)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}

	oldCwd := bc.currentCwdForContext(chatID, target.ThreadID, userID, isPrivateChat)
	cwd, err := bc.setCurrentCwd(chatID, target.ThreadID, userID, target.Path)
	if err != nil {
		log.Printf("cwd: rejected binding chat=%d thread=%d err=%v", chatID, target.ThreadID, err)
		msg := fmt.Sprintf("❌ Diretório inválido, inexistente ou não permitido. Detalhe: %s", err.Error())
		return SendTextWithThread(bc.bot, c.Chat(), msg, threadID)
	}
	bc.resetSessionOnProjectChange(chatID, target.ThreadID, userID, oldCwd, cwd)
	var msg string
	switch target.Scope {
	case "group":
		msg = fmt.Sprintf("✅ Projeto fixado para o grupo: `%s`\n\nOutros tópicos herdarão este caminho automaticamente. Essa configuração é persistente.", cwd)
	default:
		msg = fmt.Sprintf("✅ Projeto fixado para este tópico: `%s`\n\nEssa configuração é persistente até você trocar ou limpar com `/cwd clear`.", cwd)
		if !target.Explicit && threadID > 0 {
			msg += "\n\n💡 Para aplicar ao grupo todo, use `/cwd --group <caminho>`."
		}
	}
	return SendTextWithThread(bc.bot, c.Chat(), msg, threadID)
}

func (bc *BotController) handleStopCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())

	if bc.cancelActiveRun(chatID, threadID, userID) {
		return SendTextWithThread(bc.bot, c.Chat(), "🛑 Processamento interrompido. A sessão foi preservada.", threadID)
	}
	return SendTextWithThread(bc.bot, c.Chat(), "Nenhum processamento ativo para interromper.", threadID)
}

func (bc *BotController) handleResetCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	reply, err := bc.resetCurrentSession(chatID, threadID, true, userID, c.Chat().Type == telebot.ChatPrivate)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
}

func (bc *BotController) handleUsageCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	reply, err := bc.cmdUsage(c.Chat().ID, threadID, userID)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
	}
	if bc.richMessagesEnabled() {
		return sendRichOrClassic(bc.bot, c.Chat(), reply, threadID, "usage")
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
}

func (bc *BotController) handleStatusCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	reply, err := bc.cmdStatus(c.Chat().ID, threadID, userID, c.Chat().Type == telebot.ChatPrivate)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
}

func (bc *BotController) handleCronCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	if bc.cronHandler == nil {
		return SendTextWithThread(bc.bot, c.Chat(), "Cron não está disponível.", c.Message().ThreadID)
	}
	payload := strings.TrimSpace(c.Message().Payload)
	if payload == "" || payload == "list" {
		return bc.sendCronMenu(c, 0, false)
	}
	if strings.HasPrefix(payload, "review ") {
		return bc.sendCronReview(c, strings.TrimSpace(strings.TrimPrefix(payload, "review ")))
	}
	if strings.HasPrefix(payload, "revoke ") {
		return bc.revokeCronApproval(c, strings.TrimSpace(strings.TrimPrefix(payload, "revoke ")))
	}

	userID := fmt.Sprintf("%d", c.Sender().ID)
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID

	// Resolve sender's profile timezone for recurring cron jobs.
	// userTimezone validates the IANA name and falls back to UTC on any
	// error (with a log line), matching the natural-language cron path so
	// a corrupt profile timezone can't fail job creation.
	tzName, _ := bc.userTimezone(safeSenderID(c.Sender()))

	// Creation commands run the shared confirmation flow (direct approval
	// plus one buttoned reply in this thread); every other command keeps
	// the plain-text dispatch below.
	if strings.HasPrefix(payload, "add ") || strings.HasPrefix(payload, "once ") {
		return bc.handleCronCreateCommand(c, payload)
	}

	reply, err := bc.cronHandler.HandleText(context.Background(), userID, chatID, threadID, "/cron "+payload, tzName)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
	}
	if reply != "" {
		return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
	}
	return nil
}

// handleCronCreateCommand runs the shared confirmation flow for an
// "/cron add|once" payload: direct approval when the live message and
// stored permissions allow it, then one buttoned reply in this thread.
// Directness is computed from the live message here and passed explicitly;
// it is stored nowhere and confers no authority by itself.
func (bc *BotController) handleCronCreateCommand(c telebot.Context, payload string) error {
	tzName, tzLoc := bc.userTimezone(safeSenderID(c.Sender()))
	userID := fmt.Sprintf("%d", c.Sender().ID)
	threadID := c.Message().ThreadID
	jobID, usage, err := bc.cronHandler.CreateCronJobFromCommand(context.Background(), payload, userID, c.Chat().ID, threadID, tzName)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
	}
	if usage != "" {
		return SendTextWithThread(bc.bot, c.Chat(), usage, threadID)
	}
	if jobID == "" {
		return nil
	}
	return bc.confirmCronCreation(c, jobID, userID, cronRequestIsDirect(c), false, tzName, tzLoc)
}

const modelsPerPage = 10

// modelCatalogTimeout covers the bridge list-models refresh, which has its own
// 15s network abort. The extra headroom lets the bridge return its last
// persisted catalog instead of the caller canceling at the same instant.
const modelCatalogTimeout = 30 * time.Second

func (bc *BotController) handleModelCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	args := strings.TrimSpace(c.Message().Payload)
	threadID := c.Message().ThreadID
	if args != "" {
		if !bc.isOwner(c) {
			return SendTextWithThread(bc.bot, c.Chat(), "Permissão negada.", threadID)
		}
		if isRefreshModelName(args) {
			reply, err := bc.cmdRefreshModels()
			if err != nil {
				return SendErrorWithThread(bc.bot, c.Chat(), fmt.Sprintf("Erro: %v", err), threadID)
			}
			return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
		}
		reply, err := bc.cmdSetModel(c, "/model "+args)
		if err != nil {
			return SendErrorWithThread(bc.bot, c.Chat(), fmt.Sprintf("Erro: %v", err), threadID)
		}
		return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
	}

	currentLine := bc.currentModelLine()
	if bc.activeModelLister() == nil {
		return SendTextWithThread(bc.bot, c.Chat(), currentLine+"\n\nBridge indisponível.", threadID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), modelCatalogTimeout)
	defer cancel()
	// Opening /model is an explicit request to see PI's current catalog.
	// Bypass Aurelia's 5-minute cache so newly added PI models show up without
	// requiring the user to know about /model refresh first.
	models, err := bc.getModels(ctx, true)
	if err != nil {
		log.Printf("model list failed: %v", err)
		return SendTextWithThread(bc.bot, c.Chat(), currentLine+fmt.Sprintf("\n\nLista não disponível: %v", err), threadID)
	}
	if len(models) == 0 {
		// Empty responses are not cached; try once more in case the bridge was cold.
		models, err = bc.getModels(ctx, true)
		if err != nil {
			return SendTextWithThread(bc.bot, c.Chat(), currentLine+fmt.Sprintf("\n\nLista não disponível: %v", err), threadID)
		}
		if len(models) == 0 {
			return SendTextWithThread(bc.bot, c.Chat(), currentLine+"\n\nNenhum modelo disponível.", threadID)
		}
	}

	if err := bc.sendProviderMenu(c, false); err != nil {
		log.Printf("model menu send failed: %v", err)
		return err
	}
	return nil
}

func (bc *BotController) sendProviderMenu(c telebot.Context, edit bool) error {
	return bc.sendProviderMenuMessage(c, edit, "")
}

func (bc *BotController) sendProviderMenuMessage(c telebot.Context, edit bool, prefix string) error {
	bc.modelCacheMu.Lock()
	models := bc.modelCache
	bc.modelCacheMu.Unlock()

	grouped := make(map[string]bool)
	for _, m := range models {
		grouped[m.Provider] = true
	}
	var providers []string
	for p := range grouped {
		providers = append(providers, p)
	}
	sort.Strings(providers)

	menu := &telebot.ReplyMarkup{}
	var rows []telebot.Row
	rows = append(rows, menu.Row(menu.Data("🔄 Atualizar modelos", "mdl_refresh")))
	for _, prov := range providers {
		rows = append(rows, menu.Row(menu.Data(prov, "mdl_prov_"+prov)))
	}
	rows = append(rows, menu.Row(menu.Data("❌ Cancelar", "mdl_cancel")))
	menu.Inline(rows...)

	currentLine := bc.currentModelLine()
	msg := currentLine + "\n\n**Selecione o provedor:**"
	if prefix != "" {
		msg = prefix + "\n\n" + msg
	}
	if edit {
		return c.Edit(msg, menu)
	}
	return c.Send(msg, &telebot.SendOptions{ThreadID: c.Message().ThreadID}, menu)
}

func (bc *BotController) handleModelCallback(c telebot.Context) error {
	// Acknowledge callback to stop Telegram loading spinner.
	// This runs for ALL callbacks (bootstrap, model, etc.), which is harmless.
	_ = bc.bot.Respond(c.Callback(), &telebot.CallbackResponse{})

	data := c.Data()

	// Telebot sends callback data as "\f<unique>|<payload>"
	// c.Data() returns the full callback data from Telegram (with \f prefix)
	// Strip the leading \f before checking
	if len(data) > 0 && data[0] == '\f' {
		data = data[1:]
	}

	// Split by | to get just the unique part (ignore payload we don't use)
	if idx := strings.IndexByte(data, '|'); idx >= 0 {
		data = data[:idx]
	}
	log.Printf("model callback: data=%q owner=%t", data, bc.isOwner(c))

	// Route by the model identifier prefix
	switch {
	case data == "mdl_refresh":
		if !bc.isOwner(c) {
			return c.Edit("Permissão negada.")
		}
		return bc.refreshModelsFromCallback(c)
	case strings.HasPrefix(data, "mdl_prov_"):
		return bc.showModelPage(c, strings.TrimPrefix(data, "mdl_prov_"), 0)
	case strings.HasPrefix(data, "mdl_set_"):
		if !bc.isOwner(c) {
			return c.Edit("Permissão negada.")
		}
		return bc.setModelFromCallback(c, strings.TrimPrefix(data, "mdl_set_"))
	case strings.HasPrefix(data, "mdl_next_"):
		return bc.showModelPage(c, strings.TrimPrefix(data, "mdl_next_"), 1)
	case strings.HasPrefix(data, "mdl_prev_"):
		return bc.showModelPage(c, strings.TrimPrefix(data, "mdl_prev_"), -1)
	case data == "mdl_back":
		return bc.sendProviderMenu(c, true)
	case data == "mdl_cancel":
		return c.Edit("✅ Operação cancelada. O modelo continua: **" + bc.config.ModelDisplayName() + "**.")
	default:
		return nil
	}
}

func (bc *BotController) refreshModelsFromCallback(c telebot.Context) error {
	log.Printf("model refresh: start")
	// Always send a new message instead of editing — ensures visibility of
	// errors and allows users to see what models were refreshed. Editing can
	// fail silently if the message was deleted or timing issues occur.
	ctx, cancel := context.WithTimeout(context.Background(), modelCatalogTimeout)
	defer cancel()

	if bc.activeModelLister() == nil {
		return SendTextWithThread(bc.bot, c.Chat(), "Bridge indisponível. Tente novamente em alguns minutos.", c.Message().ThreadID)
	}

	models, err := bc.getModels(ctx, true)
	if err != nil {
		log.Printf("model refresh failed: %v", err)
		return SendErrorWithThread(bc.bot, c.Chat(), fmt.Sprintf("Erro ao atualizar modelos: %v", err), c.Message().ThreadID)
	}
	if len(models) == 0 {
		return SendTextWithThread(bc.bot, c.Chat(), "Nenhum modelo disponível após atualização.", c.Message().ThreadID)
	}

	// The timestamp makes repeated refreshes visibly change in Telegram instead
	// of failing with "message is not modified" when the provider list is equal.
	// Send a new message rather than editing the callback message: a stale or
	// expired callback message would otherwise swallow the result.
	prefix := formatModelRefreshSummary(models, time.Now())
	if err := bc.sendProviderMenuMessage(c, false, prefix); err != nil {
		log.Printf("model refresh: send menu failed: %v", err)
		return SendTextWithThread(bc.bot, c.Chat(), prefix+"\n\nUse /model para abrir o menu.", c.Message().ThreadID)
	}
	return nil
}

func formatModelRefreshSummary(models []bridge.ModelInfo, now time.Time) string {
	summary := fmt.Sprintf("✅ Modelos atualizados: **%d** disponíveis (%s).", len(models), now.Format("15:04:05"))
	locals := formatLocalModelSummary(models)
	if locals == "" {
		return summary
	}
	return summary + "\n" + locals
}

func formatLocalModelSummary(models []bridge.ModelInfo) string {
	grouped := make(map[string][]string)
	var providers []string
	for _, m := range models {
		if !isLocalModelProvider(m.Provider) {
			continue
		}
		if _, ok := grouped[m.Provider]; !ok {
			providers = append(providers, m.Provider)
		}
		grouped[m.Provider] = append(grouped[m.Provider], m.ID)
	}
	if len(providers) == 0 {
		return ""
	}
	sort.Strings(providers)
	parts := make([]string, 0, len(providers))
	for _, provider := range providers {
		parts = append(parts, fmt.Sprintf("**%s**: %s", provider, strings.Join(grouped[provider], ", ")))
	}
	return "Locais: " + strings.Join(parts, "; ")
}

func (bc *BotController) showModelPage(c telebot.Context, data string, dir int) error {
	// data: "provider" for initial, "provider_PAGE" for pagination
	lastUnderscore := strings.LastIndex(data, "_")
	page := 0
	provider := data
	if lastUnderscore > 0 {
		if p, err := strconv.Atoi(data[lastUnderscore+1:]); err == nil {
			page = p + dir
			provider = data[:lastUnderscore]
		}
	}
	if page < 0 {
		page = 0
	}

	bc.modelCacheMu.Lock()
	models := bc.modelCache
	bc.modelCacheMu.Unlock()

	var filtered []bridge.ModelInfo
	for _, m := range models {
		if m.Provider == provider {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) == 0 {
		return nil
	}

	totalPages := (len(filtered) + modelsPerPage - 1) / modelsPerPage
	if page >= totalPages {
		page = totalPages - 1
	}

	start := page * modelsPerPage
	end := start + modelsPerPage
	if end > len(filtered) {
		end = len(filtered)
	}

	menu := &telebot.ReplyMarkup{}
	var rows []telebot.Row
	for _, m := range filtered[start:end] {
		label := m.ID
		if m.SupportsImages {
			label += " 📷"
		}
		rows = append(rows, menu.Row(menu.Data(label, "mdl_set_"+provider+"_"+m.ID)))
	}

	// Navigation row
	navRow := []telebot.Btn{}
	if page > 0 {
		navRow = append(navRow, menu.Data("◀", "mdl_prev_"+provider+"_"+strconv.Itoa(page)))
	}
	navRow = append(navRow, menu.Data(fmt.Sprintf("%d/%d", page+1, totalPages), "mdl_nop"))
	if page < totalPages-1 {
		navRow = append(navRow, menu.Data("▶", "mdl_next_"+provider+"_"+strconv.Itoa(page)))
	}
	rows = append(rows, navRow)
	rows = append(rows, menu.Row(menu.Data("← Provedores", "mdl_back")))
	rows = append(rows, menu.Row(menu.Data("❌ Cancelar", "mdl_cancel")))
	menu.Inline(rows...)

	return c.Edit(fmt.Sprintf("**%s** — página %d/%d:", provider, page+1, totalPages), menu)
}

func (bc *BotController) setModelFromCallback(c telebot.Context, data string) error {
	firstUnderscore := strings.Index(data, "_")
	if firstUnderscore <= 0 || firstUnderscore == len(data)-1 {
		return c.Edit("Modelo inválido.")
	}
	provider := data[:firstUnderscore]
	modelID := data[firstUnderscore+1:]

	// Validate against current PI state, not the cached menu. A model added
	// after the menu was rendered should still be selectable.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	models, err := bc.getModels(ctx, true)
	if err != nil {
		return c.Edit("Não consegui validar este modelo. Tente novamente.")
	}
	if !modelExists(models, provider, modelID) {
		return c.Edit("Modelo indisponível. Abra /model e tente novamente.")
	}

	oldProvider, oldModel := bc.currentModelPair()
	if err := bc.saveDefaultModel(provider, modelID); err != nil {
		log.Printf("model callback persist: %v", err)
		return c.Edit("Não consegui salvar o modelo selecionado. Tente novamente; a sessão atual foi preservada.")
	}
	logModelChange("callback", oldProvider, oldModel, provider, modelID)
	bc.invalidateModelCache()

	if bc.refreshProviderEnv != nil {
		bc.refreshProviderEnv()
	}

	chatID := c.Chat().ID
	threadID := callbackThreadID(c)
	userID := safeSenderID(c.Sender())
	resetMsg := bc.resetCurrentModelSession(chatID, threadID, userID)

	return c.Edit(fmt.Sprintf("✅ Modelo alterado para **%s**\nProvedor: **%s**\n\n%s", modelID, provider, resetMsg))
}

func modelExists(models []bridge.ModelInfo, provider, modelID string) bool {
	for _, m := range models {
		if m.Provider == provider && m.ID == modelID {
			return true
		}
	}
	return false
}

func (bc *BotController) handleMemoryCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	isPrivateChat := c.Chat().Type == telebot.ChatPrivate
	payload := strings.TrimSpace(c.Message().Payload)

	parts := strings.Fields(payload)
	var cmd string
	var args string
	if len(parts) > 0 {
		cmd = strings.ToLower(parts[0])
		if len(parts) > 1 {
			args = strings.Join(parts[1:], " ")
		}
	}

	switch cmd {
	case "", "status":
		reply, err := bc.cmdMemoryStatus(chatID, threadID, userID, isPrivateChat)
		if err != nil {
			return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
		}
		return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
	case "checkpoint":
		reply, err := bc.cmdMemoryCheckpoint(chatID, threadID, userID, isPrivateChat, "memory checkpoint "+args)
		if err != nil {
			return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), threadID)
		}
		return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
	default:
		msg := "🧠 **Memory Commands**\n\n" +
			"`/memory` or `/memory status` — Show active memory layers\n" +
			"`/memory checkpoint [note]` — Write/update a task checkpoint"
		return SendTextWithThread(bc.bot, c.Chat(), msg, threadID)
	}
}

func callbackThreadID(c telebot.Context) int {
	cb := c.Callback()
	if cb == nil || cb.Message == nil {
		return 0
	}
	return cb.Message.ThreadID
}

func (bc *BotController) handleUsersCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	reply, err := bc.cmdUsers(c)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), c.Message().ThreadID)
	}
	return SendTextWithThread(bc.bot, c.Chat(), reply, c.Message().ThreadID)
}

func (bc *BotController) handleForgetMeCommand(c telebot.Context) error {
	reply, err := bc.cmdForgetMe(c)
	if err != nil {
		return SendErrorWithThread(bc.bot, c.Chat(), err.Error(), c.Message().ThreadID)
	}
	if reply != "" {
		return SendTextWithThread(bc.bot, c.Chat(), reply, c.Message().ThreadID)
	}
	return nil
}

func (bc *BotController) handleForgetMeConfirm(c telebot.Context) error {
	senderID := safeSenderID(c.Sender())
	_ = bc.bot.Respond(c.Callback(), &telebot.CallbackResponse{Text: "Apagando dados..."})

	// Cancel active runs for this user
	_ = bc.cancelActiveRunForUser(senderID)

	// Delete cron jobs before deleting the profile. Fail closed so the user is
	// not told all data was erased while scheduled jobs may still exist.
	if bc.cronHandler != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ownerID := fmt.Sprintf("%d", senderID)
		jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, ownerID)
		if err != nil {
			_ = SendTextWithThread(bc.bot, c.Chat(), "❌ Erro ao listar seus agendamentos. Tente novamente ou contacte o admin.", callbackThreadID(c))
			return fmt.Errorf("listar agendamentos para apagar dados: %w", err)
		}
		var deleteErrs []error
		for _, j := range jobs {
			if err := bc.cronHandler.service.DeleteJobByOwner(ctx, ownerID, j.ID); err != nil {
				deleteErrs = append(deleteErrs, fmt.Errorf("apagar agendamento %s: %w", j.ID, err))
			}
		}
		if err := errors.Join(deleteErrs...); err != nil {
			_ = SendTextWithThread(bc.bot, c.Chat(), "❌ Erro ao apagar seus agendamentos. Tente novamente ou contacte o admin.", callbackThreadID(c))
			return err
		}
	}

	// Delete user data
	if bc.userStore == nil {
		return fmt.Errorf("user store unavailable")
	}
	if err := bc.userStore.Delete(senderID); err != nil {
		return err
	}

	// Edit the original message to show confirmation
	_, err := c.Bot().Send(c.Chat(), "Seus dados foram apagados. Próxima mensagem iniciará o onboarding.", &telebot.SendOptions{ThreadID: callbackThreadID(c)})
	return err
}

func (bc *BotController) handleForgetMeCancel(c telebot.Context) error {
	_ = bc.bot.Respond(c.Callback(), &telebot.CallbackResponse{Text: "Cancelado"})
	_, err := c.Bot().Send(c.Chat(), "Operação cancelada. Seus dados foram preservados.", &telebot.SendOptions{ThreadID: callbackThreadID(c)})
	return err
}

// cancelActiveRunForUser cancels all active runs for a given user across all chats/threads.
func (bc *BotController) cancelActiveRunForUser(userID int64) bool {
	if bc == nil || bc.pipeline == nil {
		return false
	}
	return bc.pipeline.CancelAllForUser(userID)
}
