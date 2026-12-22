package telegram

import (
	"fmt"
	"log"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/users"
)

// userActiveMode returns the normalized active mode from the user's profile.
// Returns "" for general/default mode or when the store is unavailable.
func (bc *BotController) userActiveMode(userID int64) string {
	if bc.userStore == nil {
		return ""
	}
	profile, err := bc.userStore.Get(userID)
	if err != nil || profile == nil {
		if err != nil {
			log.Printf("command: failed to load profile for mode user=%d: %v", userID, err)
		}
		return ""
	}
	return profile.ActiveMode
}

// userTimezone returns the IANA timezone name and *time.Location for a user.
// Falls back to UTC on any error (logs the error but does not block).
func (bc *BotController) userTimezone(userID int64) (string, *time.Location) {
	if bc.userStore == nil {
		return "", time.UTC
	}
	profile, err := bc.userStore.Get(userID)
	if err != nil || profile == nil || profile.Timezone == "" {
		if err != nil {
			log.Printf("command: failed to load profile for timezone user=%d: %v", userID, err)
		}
		return "", time.UTC
	}
	name, loc, err := users.NormalizeTimezone(profile.Timezone)
	if err != nil {
		log.Printf("telegram: invalid profile timezone user=%d timezone=%q: %v", userID, profile.Timezone, err)
		return "", time.UTC
	}
	return name, loc
}

// displayTimezoneName returns a human-readable timezone name for prompt display.
func displayTimezoneName(tzName string) string {
	if tzName == "" {
		return "UTC"
	}
	return tzName
}

// cmdSetMode handles /mode set and query commands.
func (bc *BotController) cmdSetMode(c telebot.Context, text string) (string, error) {
	userID := safeSenderID(c.Sender())
	if bc.userStore == nil {
		return "Sistema de usuários não disponível.", nil
	}

	profile, err := bc.userStore.Get(userID)
	if err != nil {
		return "", fmt.Errorf("load profile: %w", err)
	}
	if profile == nil {
		return "Perfil não encontrado. Complete o onboarding primeiro.", nil
	}
	if profile.UserID != userID {
		log.Printf("command: cmdSetMode profile user mismatch: loaded=%d sender=%d", profile.UserID, userID)
		return "", fmt.Errorf("profile user mismatch: loaded %d != sender %d", profile.UserID, userID)
	}

	// Detect query vs set
	modeText := extractModeTarget(text)
	if modeText == "" {
		// Query current mode
		display := profile.ActiveMode
		if display == "" {
			display = "general"
		}
		return fmt.Sprintf("Perfil ativo: **%s**.\n\nUse @perfil para aplicar outro perfil só na próxima mensagem.", display), nil
	}

	// Set mode. Builtin aliases are normalized; canonical/legacy profiles may
	// also be used when visible to this user.
	normalized := normalizeProfileSelection(modeText)
	selected := bc.getVisibleProfileForUser(normalized, userID, bc.isOwner(c))
	if selected == nil {
		return fmt.Sprintf("Perfil %q não encontrado ou indisponível para este usuário. Use /agents para ver os perfis disponíveis.", modeText), nil
	}
	normalized = selected.Name

	profile.ActiveMode = normalized
	if err := bc.userStore.Save(profile); err != nil {
		return "", fmt.Errorf("save profile: %w", err)
	}

	display := normalized
	if display == "" {
		display = "general"
	}
	return fmt.Sprintf("✅ Perfil alterado para **%s**. O perfil afeta como a Aurelia empacota seu pedido para o SDK.\nUse @perfil para aplicar outro perfil só na próxima mensagem.", display), nil
}

// extractModeTarget extracts the target mode from a mode command text.
// Returns "" when the message is a query (no target mode).
func extractModeTarget(text string) string {
	trimmed := strings.TrimSpace(text)
	lower := stripAccents(strings.ToLower(trimmed))

	// "/mode" alone → query
	if lower == "/mode" {
		return ""
	}
	// Query phrases
	for _, q := range []string{"qual meu modo", "qual o meu modo", "meu modo atual", "qual meu perfil", "qual o meu perfil", "meu perfil atual"} {
		if lower == q {
			return ""
		}
	}

	// "/mode developer", "/modo dev", "/perfil developer" etc.
	for _, prefix := range []string{"/mode ", "/modo ", "/perfil "} {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}

	// "modo dev", "modo desenvolvedor", "perfil dev", "perfil developer" etc.
	for _, prefix := range []string{"modo ", "perfil "} {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}

	return ""
}

// cmdExplainProfile handles /mode explain <name> and /agents explain <name>.
// Shows the profile's description, usage hints, and safe summary without
// exposing sensitive metadata (model, cwd, tools).
func (bc *BotController) cmdExplainProfile(c telebot.Context, text string) (string, error) {
	trimmed := strings.TrimSpace(text)
	lower := stripAccents(strings.ToLower(trimmed))

	// Extract profile name after "explain " prefix.
	var name string
	for _, prefix := range []string{"/mode explain ", "/modo explain ", "/perfil explain ", "/agents explain "} {
		if strings.HasPrefix(lower, prefix) {
			name = strings.TrimSpace(trimmed[len(prefix):])
			break
		}
	}
	if name == "" {
		return "Uso: /mode explain <perfil> ou /agents explain <perfil>", nil
	}

	// Normalize the name.
	normalized, _ := users.NormalizeMode(name)
	if normalized == "" {
		// Not a builtin mode — try profile registry.
		normalized = name
	}

	userID := safeSenderID(c.Sender())
	profile := bc.getVisibleProfileForUser(normalized, userID, bc.isOwner(c))
	if profile == nil {
		return fmt.Sprintf("Perfil %q não encontrado ou indisponível para este usuário. Use /agents para ver os perfis disponíveis.", name), nil
	}

	var lines []string
	lines = append(lines, fmt.Sprintf("**%s**", profile.Name))
	if profile.Description != "" {
		lines = append(lines, profile.Description)
	}

	// Usage hints.
	lines = append(lines, "\n**Uso:**")
	lines = append(lines, fmt.Sprintf("• `/mode %s` — define como perfil padrão", profile.Name))
	lines = append(lines, fmt.Sprintf("• `@%s <pedido>` — aplica só nesta mensagem", profile.Name))

	lines = append(lines, "\nResumo seguro: instruções internas, cwd, modelo e política de ferramentas ficam ocultos por padrão.")

	if len(profile.Tags) > 0 {
		tags := make([]string, len(profile.Tags))
		for i, t := range profile.Tags {
			tags[i] = "#" + t
		}
		lines = append(lines, "\n"+strings.Join(tags, " "))
	}

	return strings.Join(lines, "\n"), nil
}

func normalizeProfileSelection(name string) string {
	if normalized, err := users.NormalizeMode(name); err == nil && normalized != "" {
		return normalized
	}
	return strings.TrimSpace(name)
}

// getProfileForUser looks up a Prompt Profile by name for a specific user.
func (bc *BotController) getProfileForUser(name string, userID int64) *profiles.PromptProfile {
	if bc.profiles != nil {
		if p := bc.profiles.GetForUser(userID, name); p != nil {
			return p
		}
	}
	// Fallback: legacy agents.
	if bc.agents != nil {
		if a := bc.agents.Get(name); a != nil {
			return profiles.FromAgent(a)
		}
	}
	// Legacy: builtin mode check.
	if normalized, err := users.NormalizeMode(name); err == nil && normalized != "" {
		return bc.getBuiltinProfile(normalized)
	}
	if strings.EqualFold(name, "general") {
		return bc.getBuiltinProfile("general")
	}
	return nil
}

func (bc *BotController) getVisibleProfileForUser(name string, userID int64, isOwner bool) *profiles.PromptProfile {
	profile := bc.getProfileForUser(name, userID)
	if !profiles.ProfileVisible(profile, isOwner) {
		return nil
	}
	return profile
}

// getBuiltinProfile returns a PromptProfile from the resolver's builtins.
// Used as fallback in getProfile when no resolver is available.
func (bc *BotController) getBuiltinProfile(name string) *profiles.PromptProfile {
	if bc.profiles != nil {
		return bc.profiles.Get(name)
	}
	return nil
}
