package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func (bc *BotController) cmdListAgents(c telebot.Context) (string, error) {
	userID := safeSenderID(c.Sender())
	isOwner := bc.isOwner(c)
	isPrivate := c.Chat().Type == telebot.ChatPrivate
	verbose := strings.EqualFold(strings.TrimSpace(c.Message().Payload), "verbose")
	if verbose && (!isOwner || !isPrivate) {
		verbose = false
	}

	var all []*profiles.PromptProfile
	if bc.profiles != nil {
		all = bc.profiles.ListVisibleForUser(userID, isOwner)
	} else if bc.agents != nil {
		for _, a := range bc.agents.Agents() {
			all = append(all, profiles.FromAgent(a))
		}
	}
	if len(all) == 0 {
		return "Nenhum perfil disponível. Perfis built-in (general, developer, researcher) estão sempre disponíveis.", nil
	}

	displayActive := profiles.ActiveDefault(bc.userActiveMode(userID))

	var lines []string
	lines = append(lines, fmt.Sprintf("**Perfis disponíveis** (%d)", len(all)))
	lines = append(lines, fmt.Sprintf("Perfil ativo: **%s**", displayActive))
	lines = append(lines, "")
	for _, p := range all {
		lines = append(lines, profiles.FormatCatalogLine(p, displayActive, verbose))
	}
	lines = append(lines, "")
	lines = append(lines, "Use `/mode <perfil>` para definir o perfil padrão.")
	lines = append(lines, "Use `@perfil <pedido>` para aplicar um perfil só nesta mensagem.")
	if isOwner && isPrivate {
		lines = append(lines, "Use `/agents verbose` para ver hints de execução (modelo, capability).")
	}

	return strings.Join(lines, "\n"), nil
}

func (bc *BotController) cmdListModels() (string, error) {
	// Always show current model first
	currentLine := bc.currentModelLine()

	if bc.activeModelLister() == nil {
		return currentLine + "\n\nProcessador não disponível para listar modelos. Use /model auto para usar o PI default.", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), modelCatalogTimeout)
	defer cancel()

	models, err := bc.getModels(ctx, true)
	if err != nil {
		return currentLine + fmt.Sprintf("\n\nLista não disponível: %v", err), nil
	}

	var lines []string
	lines = append(lines, currentLine)
	lines = append(lines, "\n\n**Modelos disponíveis:**")

	// Group by provider (limit to 25 for Telegram readability)
	type provInfo struct{ models []string }
	grouped := make(map[string]*provInfo)
	var providerOrder []string
	for _, m := range models {
		if grouped[m.Provider] == nil {
			grouped[m.Provider] = &provInfo{}
			providerOrder = append(providerOrder, m.Provider)
		}
		display := fmt.Sprintf("`%s`", m.ID)
		if m.SupportsImages {
			display += " 📷"
		}
		grouped[m.Provider].models = append(grouped[m.Provider].models, display)
	}

	sortModelProviderOrder(providerOrder, bc.config.DefaultProvider)

	displayed := 0
	const maxDisplay = 25
	for _, prov := range providerOrder {
		if displayed >= maxDisplay {
			remaining := len(models) - displayed
			lines = append(lines, fmt.Sprintf("\n... e mais %d modelos", remaining))
			break
		}
		lines = append(lines, fmt.Sprintf("\n%s:", prov))
		for _, m := range grouped[prov].models {
			if displayed >= maxDisplay {
				break
			}
			lines = append(lines, fmt.Sprintf("  %s", m))
			displayed++
		}
	}

	lines = append(lines, "\n\nUse /model <nome> para trocar ou /model auto para usar o PI default.")
	lines = append(lines, "Lista atualizada agora a partir do PI. Diga 'atualiza modelos' para forçar novo refresh.")
	return strings.Join(lines, "\n"), nil
}

func sortModelProviderOrder(providers []string, currentProvider string) {
	sort.SliceStable(providers, func(i, j int) bool {
		leftRank := modelProviderDisplayRank(providers[i], currentProvider)
		rightRank := modelProviderDisplayRank(providers[j], currentProvider)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		return strings.ToLower(providers[i]) < strings.ToLower(providers[j])
	})
}

func modelProviderDisplayRank(provider, currentProvider string) int {
	if currentProvider != "" && provider == currentProvider {
		return 0
	}
	if isLocalModelProvider(provider) {
		return 1
	}
	return 2
}

func isLocalModelProvider(provider string) bool {
	normalized := strings.ToLower(provider)
	return strings.Contains(normalized, "ollama") ||
		strings.Contains(normalized, "lm-studio") ||
		strings.Contains(normalized, "llamacpp")
}

func (bc *BotController) cmdRefreshModels() (string, error) {
	if bc.activeModelLister() == nil {
		return "Processador não disponível para atualizar modelos.", nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), modelCatalogTimeout)
	defer cancel()

	models, err := bc.getModels(ctx, true)
	if err != nil {
		return "", fmt.Errorf("falha ao atualizar modelos: %w", err)
	}
	if len(models) == 0 {
		return "Nenhum modelo disponível após atualização.", nil
	}
	return fmt.Sprintf("✅ Modelos atualizados: **%d** disponíveis. Use /model para abrir o menu.", len(models)), nil
}

func (bc *BotController) cmdSetModel(c telebot.Context, text string) (string, error) {
	if !bc.isOwner(c) {
		return "Permissão negada. Apenas o owner pode trocar o modelo.", nil
	}

	// Extract the model name from the text
	modelName := extractModelName(text)
	if modelName == "" {
		return "Use /model <nome>, /model auto ou 'muda modelo para <nome>' para trocar.\n\n" +
			"Digite 'lista modelos' para ver as opções disponíveis.", nil
	}
	if isRefreshModelName(modelName) {
		return bc.cmdRefreshModels()
	}
	if isAutoModelName(modelName) {
		return bc.setModelAuto(c)
	}
	if bc.activeModelLister() == nil {
		return "Processador não disponível.", nil
	}

	matched, err := bc.validateModelSelection(modelName)
	if err != nil {
		return "", err
	}
	if matched == nil {
		return fmt.Sprintf("Modelo %q não encontrado. Use 'lista modelos' para ver as opções.", modelName), nil
	}

	return bc.applyModelSelection(c, matched)
}

// validateModelSelection resolves modelName against the current PI registry.
// Always force-refresh: the user just typed a specific model name, so they
// expect validation against the current PI state, not a 5-min-old cache.
// A stale cache would falsely reject a model added to PI moments ago,
// forcing the user to run /model refresh first. The 1-15s latency is
// a fair price for accurate validation.
func (bc *BotController) validateModelSelection(modelName string) (*bridge.ModelInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	available, err := bc.getModels(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("falha ao consultar modelos: %w", err)
	}

	for i := range available {
		m := available[i]
		fullID := m.ID
		fullWithProvider := m.Provider + "/" + m.ID
		if strings.EqualFold(modelName, fullID) || strings.EqualFold(modelName, fullWithProvider) {
			return &m, nil
		}
	}
	return nil, nil
}

// applyModelSelection persists the matched model, refreshes provider env and
// the model cache, resets the current model session and renders the reply.
func (bc *BotController) applyModelSelection(c telebot.Context, matched *bridge.ModelInfo) (string, error) {
	oldProvider, oldModel := bc.currentModelPair()
	if err := bc.saveDefaultModel(matched.Provider, matched.ID); err != nil {
		return "", fmt.Errorf("falha ao salvar configuração: %w", err)
	}
	logModelChange("command", oldProvider, oldModel, matched.Provider, matched.ID)

	// Re-export provider env so the bridge sees the new API key on its next query.
	if bc.refreshProviderEnv != nil {
		bc.refreshProviderEnv()
	}

	// Invalidate the model cache after provider env changes so the next
	// /model listing reflects the new API key + provider configuration.
	// Without this, a stale cache could list models from the previous
	// provider (whose API key may no longer be valid).
	bc.invalidateModelCache()

	userID := safeSenderID(c.Sender())
	resetMsg := bc.resetCurrentModelSession(c.Chat().ID, c.Message().ThreadID, userID)

	return fmt.Sprintf("✅ Modelo alterado para **%s** (provedor: **%s**)\n%s\nPróxima mensagem usará o novo modelo.", matched.ID, matched.Provider, resetMsg), nil
}

func (bc *BotController) setModelAuto(c telebot.Context) (string, error) {
	return bc.setModelAutoForScope(c.Chat().ID, c.Message().ThreadID, safeSenderID(c.Sender()))
}

func (bc *BotController) setModelAutoForScope(chatID int64, threadID int, userID int64) (string, error) {
	oldProvider, oldModel := bc.currentModelPair()
	if err := bc.saveDefaultModel("", ""); err != nil {
		return "", fmt.Errorf("falha ao salvar configuração: %w", err)
	}
	logModelChange("auto", oldProvider, oldModel, "", "")
	bc.invalidateModelCache()
	if bc.refreshProviderEnv != nil {
		bc.refreshProviderEnv()
	}
	resetMsg := bc.resetCurrentModelSession(chatID, threadID, userID)
	return "✅ Modelo alterado para **PI default**\n" + resetMsg + "\nPróxima mensagem usará a seleção automática do PI.", nil
}

func (bc *BotController) resetCurrentModelSession(chatID int64, threadID int, userID ...int64) string {
	uid := int64(0)
	if len(userID) > 0 {
		uid = userID[0]
	}
	if bc.sessions != nil {
		bc.sessions.ClearSessionForUser(chatID, threadID, uid)
	}
	return formatModelResetSummary(threadID)
}

func formatModelResetSummary(threadID int) string {
	if threadID > 0 {
		return "Sessão deste tópico foi resetada."
	}
	return "Sessão privada resetada."
}

// extractModelName pulls the model name from a set-model command. Returns
// empty when the text doesn't match a known prefix — earlier versions used
// the last word as a fallback, which caused arbitrary messages classified as
// CmdSetModel to attempt model switches with garbage (e.g. "amigo").
func extractModelName(text string) string {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)

	prefixes := []string{
		"/model ",
		"muda modelo para ",
		"mudar modelo para ",
		"troca modelo para ",
		"trocar modelo para ",
		"escolhe modelo ",
		"seleciona modelo ",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}

	return ""
}

func isAutoModelName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "auto")
}

func isRefreshModelName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "refresh")
}

func (bc *BotController) applyConfiguredModelOptions(options *bridge.RequestOptions) {
	if bc == nil || bc.config == nil || bc.config.IsModelAuto() || options == nil {
		return
	}
	if bc.config.DefaultProvider != "" {
		options.Provider = bc.config.DefaultProvider
	}
	if bc.config.DefaultModel != "" {
		options.Model = bc.config.DefaultModel
	}
}

func (bc *BotController) currentModelLine() string {
	if bc == nil || bc.config == nil || bc.config.IsModelAuto() {
		return "Modelo atual: **PI default** (seleção automática do PI)"
	}
	return fmt.Sprintf("Modelo atual: **%s** (provedor: **%s**)", bc.config.DefaultModel, bc.config.DefaultProvider)
}

func (bc *BotController) currentModelPair() (string, string) {
	if bc == nil || bc.config == nil {
		return "", ""
	}
	return bc.config.DefaultProvider, bc.config.DefaultModel
}

func logModelChange(source, oldProvider, oldModel, newProvider, newModel string) {
	log.Printf("model change: source=%s old_provider=%q old_model=%q new_provider=%q new_model=%q", source, oldProvider, oldModel, newProvider, newModel)
}

func (bc *BotController) invalidateModelCache() {
	if bc == nil {
		return
	}
	bc.modelCacheMu.Lock()
	defer bc.modelCacheMu.Unlock()
	bc.modelCache = nil
	bc.modelCacheExpiry = time.Time{}
}

// saveDefaultModel persists the default provider and model to the config file.
func (bc *BotController) saveDefaultModel(provider, model string) error {
	if bc.config == nil {
		return fmt.Errorf("config is nil")
	}

	// Read current app.json, update, write back
	resolver, err := runtime.New()
	if err != nil {
		return fmt.Errorf("resolve instance: %w", err)
	}
	cfgPath := resolver.AppConfig()

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	var cfgMap map[string]any
	if err := json.Unmarshal(data, &cfgMap); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}

	cfgMap["default_provider"] = provider
	cfgMap["default_model"] = model

	updated, err := json.MarshalIndent(cfgMap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	// Atomic write: temp file in the same directory, then rename. Prevents
	// truncated configs (and the loss of API keys) if the process dies mid-write.
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, updated, 0600); err != nil {
		return fmt.Errorf("write config tmp: %w", err)
	}
	if err := os.Rename(tmp, cfgPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename config: %w", err)
	}

	bc.config.DefaultProvider = provider
	bc.config.DefaultModel = model
	return nil
}
