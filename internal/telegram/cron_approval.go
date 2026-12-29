package telegram

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

func formatCronApproval(review *cron.ApprovalReview) (string, error) {
	if review == nil {
		return "", fmt.Errorf("cron review is missing")
	}
	job := review.Job
	schedule := job.CronExpr
	if job.ScheduleType == "once" && job.RunAt != nil {
		schedule = job.RunAt.Format(time.RFC3339)
	}
	model := review.Model
	if model == "" {
		model = "padrão do daemon"
	}
	provider := review.Provider
	if provider == "" {
		provider = "padrão"
	}
	destination := fmt.Sprintf("chat %d, tópico %d", job.TargetChatID, job.TargetThreadID)
	if job.TargetChatID == 0 {
		destination = "sem entrega no Telegram (job interno)"
	}
	prompt := review.Prompt
	if prompt == "" {
		prompt = job.Prompt
	}
	mcpServers := mcpServersLine(review)
	memoryAdmin := "não"
	if review.AllowMemoryAdmin {
		memoryAdmin = "sim"
	}
	text := fmt.Sprintf("REVISÃO DO AGENDAMENTO\nID: %s\nDono: %s\nDestino: %s\nTipo: %s\nQuando: %s\nFuso: %s\nAgente: %s\nModelo: %s (%s)\nDiretório efetivo: %s\nTarefa:\n%s\n\nPerfil: %s\nPolítica: %s\nFerramentas solicitadas: %s\nFerramentas negadas: %s\nServidores MCP: %s\nMemória admin: %s\nCaminhos externos permitidos: %s\nPadrões de caminhos sensíveis: %s\n%s\n\nATENÇÃO: um agendamento pontual cujo horário já passou não pode ser aprovado; crie um novo com /cron once. %s Esta aprovação não é um sandbox do sistema. Pausar ou revogar após o início de uma execução não cancela essa execução.",
		job.ID, job.OwnerUserID, destination, job.ScheduleType, schedule,
		job.Timezone, job.AgentName, model, provider, review.Security.Cwd, prompt, review.Security.Profile,
		review.Security.Mode, strings.Join(review.AllowedTools, ", "), strings.Join(review.DeniedTools, ", "),
		mcpServers, memoryAdmin,
		strings.Join(review.Security.AllowedOutsideCWD, ", "), strings.Join(review.Security.SensitivePaths, ", "), webAccessLine(review), mcpWarning(review))
	if len(text) > 3500 || containsHiddenReviewCharacters(text) {
		return "", fmt.Errorf("cron job cannot be displayed in full for approval")
	}
	return text, nil
}

func shortApprovalHash(hash string) string {
	hash = strings.TrimSpace(hash)
	if len(hash) > 12 {
		return hash[:12]
	}
	if hash == "" {
		return "n/a"
	}
	return hash
}

func containsHiddenReviewCharacters(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && r != '\n' && r != '\t') {
			return true
		}
	}
	return false
}

func (bc *BotController) sendCronReview(c telebot.Context, jobID string) error {
	if c.Chat().Type != telebot.ChatPrivate || bc.cronReviews == nil || c.Sender() == nil || !bc.isAllowedUser(c.Sender().ID) {
		return c.Send("Revisão disponível somente em conversa privada com o bot.")
	}
	owner := strconv.FormatInt(safeSenderID(c.Sender()), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	review, err := bc.cronReviews.Begin(ctx, jobID, owner)
	if err != nil {
		log.Printf("cron review for job %s failed: %v", jobID, err)
		return c.Send("Não foi possível revisar esse agendamento. Confira o ID completo, o proprietário e a configuração de MCP.")
	}
	text, err := formatCronApproval(review)
	if err != nil {
		return c.Send("Não é possível mostrar o agendamento completo com segurança. A aprovação foi recusada.")
	}
	menu := &telebot.ReplyMarkup{}
	menu.Inline(menu.Row(menu.Data("Aprovar este job", "cron_approve", review.Token)))
	return c.Send(text, menu)
}

func (bc *BotController) revokeCronApproval(c telebot.Context, jobID string) error {
	if c.Chat().Type != telebot.ChatPrivate || bc.cronReviews == nil || c.Sender() == nil || !bc.isAllowedUser(c.Sender().ID) {
		return c.Send("Revogação disponível somente em conversa privada autorizada.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := bc.cronReviews.Revoke(ctx, jobID, strconv.FormatInt(c.Sender().ID, 10)); err != nil {
		return c.Send("Aprovação não encontrada para esse agendamento.")
	}
	return c.Send("Aprovação revogada para execuções futuras. Uma execução já iniciada não é cancelada.")
}

// parseCronApprovalToken accepts the bare payload delivered by telebot's
// unique-handler dispatch and, defensively, the raw "\f<unique>|<payload>"
// form some callback paths expose. The token itself remains a 32-char hex map
// key; anything else is rejected by Confirm.
func parseCronApprovalToken(data string) string {
	data = strings.TrimPrefix(data, "\f")
	if idx := strings.LastIndexByte(data, '|'); idx >= 0 {
		data = data[idx+1:]
	}
	return data
}

func (bc *BotController) handleCronApproval(c telebot.Context) error {
	if c.Callback() == nil || c.Chat() == nil || c.Chat().Type != telebot.ChatPrivate || c.Sender() == nil || !bc.isAllowedUser(c.Sender().ID) || bc.cronReviews == nil {
		return nil
	}
	_ = c.Respond(&telebot.CallbackResponse{})
	data := parseCronApprovalToken(c.Data())
	if len(data) != 32 {
		return c.Send("Confirmação inválida.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := bc.cronReviews.Confirm(ctx, data, strconv.FormatInt(c.Sender().ID, 10)); err != nil {
		return c.Send("Revisão expirada ou alterada. Revise o job novamente.")
	}
	return c.Edit("Agendamento aprovado. Ele executará conforme o agendamento e as permissões revisadas.")
}

// webAccessLine states what the job can reach on the network. The bridge adds its web utility tools
// to every allowlist unless they are denied, so a name is available when it is not denied. An MCP
// grant or Bash reaches the network whatever the web tools are, so the line names them when granted.
func webAccessLine(review *cron.ApprovalReview) string {
	denied := make(map[string]bool, len(review.DeniedTools))
	for _, name := range review.DeniedTools {
		denied[name] = true
	}
	var web []string
	bash := false
	for _, name := range review.AllowedTools {
		if strings.HasPrefix(name, "Web") {
			web = append(web, name)
		}
		if name == "Bash" {
			bash = true
		}
	}
	for _, name := range cron.WebToolNames {
		if !denied[name] {
			web = append(web, name)
		}
	}
	line := "Rede: nenhuma ferramenta web disponível."
	if len(web) > 0 {
		line = "Rede: ferramentas web disponíveis " + strings.Join(web, ", ") + "; elas acessam a rede."
	}
	if len(review.MCPServers) > 0 {
		line += " Servidores MCP concedidos podem acessar a rede."
	}
	if bash {
		line += " Bash pode acessar a rede."
	}
	return line
}

const (
	mcpWarningWhole = "Com MCP, o job pode chamar qualquer tool exposta pelos servidores listados; ações de instalação, autenticação e scripts estão bloqueadas."
	mcpWarningTools = "Com grant por ferramenta, o job só pode chamar as ferramentas listadas, pelo gateway mcp; memória, find, ls e as demais ferramentas ficam negadas. Ações de instalação, autenticação e scripts estão bloqueadas."
	mcpWarningMixed = "Servidores com grant por ferramenta aceitam só as ferramentas listadas; servidores inteiros aceitam qualquer tool exposta por eles. Ações de instalação, autenticação e scripts estão bloqueadas."
)

// mcpWarning states what the MCP grant lets the job call.
func mcpWarning(review *cron.ApprovalReview) string {
	switch {
	case len(review.MCPTools) == 0:
		return mcpWarningWhole
	case len(review.MCPTools) == len(review.MCPServers):
		return mcpWarningTools
	default:
		return mcpWarningMixed
	}
}

// mcpWholeServers names the whole-server grants; it reads "somente por ferramenta" when every grant is per tool.
func mcpWholeServers(review *cron.ApprovalReview) string {
	var whole []string
	for _, server := range review.MCPServers {
		if _, byTool := review.MCPTools[server]; !byTool {
			whole = append(whole, server)
		}
	}
	if len(whole) == 0 {
		return "somente por ferramenta"
	}
	return strings.Join(whole, ", ")
}

// mcpToolLines lists one "  - server/tool" line per granted tool.
func mcpToolLines(review *cron.ApprovalReview) string {
	var lines []string
	for _, server := range review.MCPServers {
		for _, tool := range review.MCPTools[server] {
			lines = append(lines, "\n  - "+server+"/"+tool)
		}
	}
	return strings.Join(lines, "")
}

// mcpServersLine lists whole-server grants on one line, the config hash, and one line per granted tool.
func mcpServersLine(review *cron.ApprovalReview) string {
	if len(review.MCPServers) == 0 {
		return "nenhum"
	}
	return mcpWholeServers(review) + " (config " + shortApprovalHash(review.MCPConfigHash) + ")" + mcpToolLines(review)
}
