package telegram

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

const (
	maxTopicProjectSlugLength = 40
	topicProjectPrefix        = "aurelia-"
	topicProjectMarkerName    = ".ai-memory.toml"
	groupsDirName             = "groups"
	topicsDirName             = "topics"
	generalDirName            = "general"
)

var (
	topicProjectSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	memoryWorkspacePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

const topicProjectCaptureIgnorePaths = `
[capture]
ignore_paths = [
  "~/.ssh/**",
  "~/.config/**",
  "~/.local/**",
  "~/.pi/**",
  "~/.cache/**",
  "~/.npm/**",
  "~/.docker/**",
  "~/.aurelia/**",
  "~/.agents/**",
  "~/DevCodes/**",
  "~/FotosBkp/**",
  "~/Raws/**",
  "~/#recycle/**",
  "~/lost+found/**",
]
`

// normalizeTopicSlug turns a human topic name into a safe project slug.
// It accepts common Portuguese accents, spaces and underscores but never
// path separators or traversal sequences.
func normalizeTopicSlug(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "", fmt.Errorf("uso: /topic init <slug>")
	}
	value = strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u",
		"ç", "c",
	).Replace(value)
	value = strings.ReplaceAll(value, "_", "-")
	value = strings.ReplaceAll(value, " ", "-")
	for strings.Contains(value, "--") {
		value = strings.ReplaceAll(value, "--", "-")
	}
	value = strings.Trim(value, "-")
	if len(value) > maxTopicProjectSlugLength {
		value = strings.TrimRight(value[:maxTopicProjectSlugLength], "-")
	}
	if value == "" || !topicProjectSlugPattern.MatchString(value) {
		return "", fmt.Errorf("slug inválido; use letras a-z, números e hífen (ex: finanças -> financas)")
	}
	return value, nil
}

// topicProjectNameFor names an ai-memory project inside a group namespace.
// Group General uses topicSlug "general"; Telegram topics use their slug.
func topicProjectNameFor(groupSlug, topicSlug string) string {
	return topicProjectPrefix + groupSlug + "-" + topicSlug
}

// groupSlugFromCWD extracts <slug> from a path containing a groups/<slug>
// segment and returns the group root (.../groups/<slug>). The last segment
// wins so nested layouts are handled predictably.
func groupSlugFromCWD(cwd string) (groupSlug, groupRoot string, ok bool) {
	if strings.TrimSpace(cwd) == "" || !filepath.IsAbs(cwd) {
		return "", "", false
	}
	clean := filepath.Clean(cwd)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 2; i >= 0; i-- {
		if parts[i] != groupsDirName {
			continue
		}
		slug := parts[i+1]
		if !topicProjectSlugPattern.MatchString(slug) {
			return "", "", false
		}
		prefix := strings.Join(parts[:i], string(filepath.Separator))
		if prefix == "" {
			prefix = string(filepath.Separator)
		}
		return slug, filepath.Join(prefix, groupsDirName, slug), true
	}
	return "", "", false
}

type topicLayout struct {
	GroupSlug string
	TopicRoot string
	Workspace string
}

// topicLayoutFromGroupCWD derives the topic root for a group whose General
// binding lives under .../groups/<slug>/general (or any path containing that
// segment).
func topicLayoutFromGroupCWD(cwd, workspace string) (topicLayout, bool) {
	slug, groupRoot, ok := groupSlugFromCWD(cwd)
	if !ok {
		return topicLayout{}, false
	}
	return topicLayout{
		GroupSlug: slug,
		TopicRoot: filepath.Join(groupRoot, topicsDirName),
		Workspace: workspace,
	}, true
}

// fallbackGroupSlug is the deterministic namespace for a group without a
// structured General binding.
func fallbackGroupSlug(chatID int64) string {
	id := chatID
	if id < 0 {
		id = -id
	}
	return "g" + strconv.FormatInt(id, 10)
}

// resolveTopicLayout finds the group namespace for new topics. A structured
// General binding (.../groups/<slug>/general) wins; otherwise the group gets
// a deterministic g<chatID> namespace under its current base or the user's
// default_cwd.
func (bc *BotController) resolveTopicLayout(chatID, userID int64) (topicLayout, error) {
	var groupBinding *projectbinding.ProjectBinding
	if bc.bindings != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		binding, err := bc.bindings.Get(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: 0})
		if err != nil {
			return topicLayout{}, fmt.Errorf("carregar binding do grupo: %w", err)
		}
		groupBinding = binding
	}

	workspace := "personal"
	base := ""
	if groupBinding != nil && strings.TrimSpace(groupBinding.CWD) != "" {
		base = filepath.Clean(groupBinding.CWD)
		ws, err := readWorkspaceFromMarker(filepath.Join(base, topicProjectMarkerName))
		if err != nil {
			return topicLayout{}, err
		}
		if ws != "" {
			workspace = ws
		}
		if layout, ok := topicLayoutFromGroupCWD(base, workspace); ok {
			return layout, nil
		}
	}

	if base == "" {
		if bc.userStore == nil || userID == 0 {
			return topicLayout{}, fmt.Errorf("configure seu `default_cwd` ou `/cwd --group <path>` antes de criar tópicos")
		}
		profile, err := bc.userStore.Get(userID)
		if err != nil {
			return topicLayout{}, fmt.Errorf("carregar perfil: %w", err)
		}
		if profile == nil || strings.TrimSpace(profile.DefaultCWD) == "" {
			return topicLayout{}, fmt.Errorf("configure seu `default_cwd` ou `/cwd --group <path>` antes de criar tópicos")
		}
		resolved, err := runtime.ResolveProjectCwd(profile.DefaultCWD)
		if err != nil {
			return topicLayout{}, fmt.Errorf("default_cwd inválido: %w", err)
		}
		base = resolved
	}

	if !filepath.IsAbs(base) {
		return topicLayout{}, fmt.Errorf("base do grupo inválida: %q", base)
	}
	groupSlug := fallbackGroupSlug(chatID)
	return topicLayout{
		GroupSlug: groupSlug,
		TopicRoot: filepath.Join(base, groupsDirName, groupSlug, topicsDirName),
		Workspace: workspace,
	}, nil
}

// readWorkspaceFromMarker reads workspace = "..." from an ai-memory marker.
func readWorkspaceFromMarker(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "workspace") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) != "workspace" {
			continue
		}
		value := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if !memoryWorkspacePattern.MatchString(value) {
			return "", fmt.Errorf("workspace inválido no marker %s", path)
		}
		return value, nil
	}
	return "", nil
}

func writeTopicMarker(dir, workspace, project string) error {
	marker := filepath.Join(dir, topicProjectMarkerName)
	content := fmt.Sprintf("workspace = %q\nproject = %q\n%s", workspace, project, topicProjectCaptureIgnorePaths)
	tmp, err := os.CreateTemp(dir, ".ai-memory.toml.tmp-*")
	if err != nil {
		return fmt.Errorf("criar marker temporário: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("ajustar permissões do marker: %w", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("escrever marker: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("fechar marker: %w", err)
	}
	if err := os.Rename(tmpName, marker); err != nil {
		return fmt.Errorf("publicar marker: %w", err)
	}
	return nil
}

// provisionProjectDir creates dir and writes its ai-memory marker. An existing
// directory is only accepted when its marker names the same workspace/project;
// the operation is idempotent.
func provisionProjectDir(dir, project, workspace string) (string, string, error) {
	if !filepath.IsAbs(dir) {
		return "", "", fmt.Errorf("project dir must be absolute: %q", dir)
	}
	if !topicProjectSlugPattern.MatchString(project) {
		return "", "", fmt.Errorf("project inválido: %q", project)
	}
	if !memoryWorkspacePattern.MatchString(workspace) {
		return "", "", fmt.Errorf("workspace inválido: %q", workspace)
	}
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", "", fmt.Errorf("criar diretório do projeto: %w", err)
	}
	marker := filepath.Join(dir, topicProjectMarkerName)
	if _, err := os.Stat(marker); err == nil {
		existingWorkspace, err := readWorkspaceFromMarker(marker)
		if err != nil {
			return "", "", err
		}
		existingProject, err := readProjectFromMarker(marker)
		if err != nil {
			return "", "", err
		}
		if existingWorkspace != workspace || existingProject != project {
			return "", "", fmt.Errorf("diretório já aponta para outro projeto (%s/%s)", existingWorkspace, existingProject)
		}
		return dir, project, nil
	} else if !os.IsNotExist(err) {
		return "", "", fmt.Errorf("verificar marker do projeto: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", fmt.Errorf("ler diretório do projeto: %w", err)
	}
	if len(entries) > 0 {
		return "", "", fmt.Errorf("diretório já existe sem marker; escolha outro slug")
	}
	if err := writeTopicMarker(dir, workspace, project); err != nil {
		return "", "", err
	}
	return dir, project, nil
}

// provisionTopicProject creates topicRoot/<slug> and its ai-memory marker.
func provisionTopicProject(topicRoot, slug, project, workspace string) (string, string, error) {
	if !filepath.IsAbs(topicRoot) {
		return "", "", fmt.Errorf("topic root must be absolute: %q", topicRoot)
	}
	if !topicProjectSlugPattern.MatchString(slug) || len(slug) > maxTopicProjectSlugLength {
		return "", "", fmt.Errorf("slug inválido: %q", slug)
	}
	return provisionProjectDir(filepath.Join(filepath.Clean(topicRoot), slug), project, workspace)
}

// provisionGroupProject creates base/groups/<slug>/general and its marker.
func provisionGroupProject(base, slug, workspace string) (string, string, error) {
	if !filepath.IsAbs(base) {
		return "", "", fmt.Errorf("workspace base must be absolute: %q", base)
	}
	if !topicProjectSlugPattern.MatchString(slug) || len(slug) > maxTopicProjectSlugLength {
		return "", "", fmt.Errorf("slug inválido: %q", slug)
	}
	project := topicProjectNameFor(slug, generalDirName)
	dir := filepath.Join(filepath.Clean(base), groupsDirName, slug, generalDirName)
	return provisionProjectDir(dir, project, workspace)
}

func readProjectFromMarker(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "project") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) != "project" {
			continue
		}
		value := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if !topicProjectSlugPattern.MatchString(value) {
			return "", fmt.Errorf("project inválido no marker %s", path)
		}
		return value, nil
	}
	return "", nil
}

func (bc *BotController) topicWorkspace(chatID int64) (string, error) {
	if bc.bindings != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		binding, err := bc.bindings.Get(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: 0})
		if err != nil {
			return "", err
		}
		if binding != nil && binding.CWD != "" {
			workspace, err := readWorkspaceFromMarker(filepath.Join(binding.CWD, topicProjectMarkerName))
			if err != nil {
				return "", err
			}
			if workspace != "" {
				return workspace, nil
			}
		}
	}
	return "personal", nil
}

// existingTopicBinding returns the current topic binding when it already
// points at the requested slug. This keeps /topic init idempotent across
// layout changes: a legacy topics/<slug> binding is reused, not moved.
func (bc *BotController) existingTopicBinding(chatID int64, threadID int, slug string) (*projectbinding.ProjectBinding, error) {
	if bc.bindings == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	binding, err := bc.bindings.Get(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
	if err != nil || binding == nil {
		return nil, err
	}
	if filepath.Base(filepath.Clean(binding.CWD)) != slug {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Join(binding.CWD, topicProjectMarkerName)); err != nil {
		return nil, nil
	}
	return binding, nil
}

// topicDirOccupied reports whether dir exists with content. An empty
// directory is safe to adopt; a non-empty one belongs to another topic.
func topicDirOccupied(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil {
		return !os.IsNotExist(err)
	}
	if !info.IsDir() {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	return len(entries) > 0
}

func (bc *BotController) handleTopicCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())
	args := strings.TrimSpace(c.Message().Payload)

	if c.Chat().Type == telebot.ChatPrivate {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Use `/topic init <slug>` dentro de um tópico de grupo.", threadID)
	}
	if threadID <= 0 {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Este comando deve ser usado dentro de um tópico, não no General.", threadID)
	}
	fields := strings.Fields(args)
	if len(fields) != 2 || strings.ToLower(fields[0]) != "init" {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Uso: `/topic init <slug>` (ex: `/topic init financas`).", threadID)
	}
	slug, err := normalizeTopicSlug(fields[1])
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}
	if userID == 0 {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Não foi possível identificar o usuário.", threadID)
	}

	existing, err := bc.existingTopicBinding(chatID, threadID, slug)
	if err != nil {
		log.Printf("topic init: load binding chat=%d thread=%d: %v", chatID, threadID, err)
		return SendErrorWithThread(bc.bot, c.Chat(), "Não foi possível consultar o binding deste tópico.", threadID)
	}
	if existing != nil {
		markerPath := filepath.Join(existing.CWD, topicProjectMarkerName)
		workspace, wsErr := readWorkspaceFromMarker(markerPath)
		project, projectErr := readProjectFromMarker(markerPath)
		if wsErr != nil || projectErr != nil || workspace == "" || project == "" {
			reply := fmt.Sprintf("✅ Tópico já configurado em `%s`.\n\nNada foi alterado.", existing.CWD)
			return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
		}
		reply := fmt.Sprintf("✅ Tópico já configurado.\n\nWorkspace: `%s`\nProjeto: `%s/%s`\nCaminho: `%s`\n\nNada foi alterado.", workspace, workspace, project, existing.CWD)
		return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
	}

	layout, err := bc.resolveTopicLayout(chatID, userID)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}
	project := topicProjectNameFor(layout.GroupSlug, slug)
	if topicDirOccupied(filepath.Join(layout.TopicRoot, slug)) {
		return SendTextWithThread(bc.bot, c.Chat(), fmt.Sprintf("❌ Já existe um projeto de tópico com o slug `%s` neste grupo. Escolha outro slug.", slug), threadID)
	}
	cwd, project, err := provisionTopicProject(layout.TopicRoot, slug, project, layout.Workspace)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}
	oldCwd := bc.currentCwdForContext(chatID, threadID, userID, c.Chat().Type == telebot.ChatPrivate)
	boundCwd, err := bc.setCurrentCwd(chatID, threadID, userID, cwd)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Diretório criado, mas o binding falhou: "+err.Error(), threadID)
	}
	cwd = boundCwd
	bc.resetSessionOnProjectChange(chatID, threadID, userID, oldCwd, cwd)
	reply := fmt.Sprintf("✅ Tópico isolado.\n\nGrupo: `%s`\nWorkspace: `%s`\nProjeto: `%s/%s`\nCaminho: `%s`\n\nA memória deste tópico agora é separada do DM e dos outros tópicos.", layout.GroupSlug, layout.Workspace, layout.Workspace, project, cwd)
	return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
}

// handleTopicCreated auto-provisions a project for a forum topic as soon as
// Telegram announces it. It is a no-op when the topic already has a binding.
func (bc *BotController) handleTopicCreated(c telebot.Context) error {
	msg := c.Message()
	if msg == nil || msg.TopicCreated == nil {
		return nil
	}
	chat := c.Chat()
	if chat == nil || (chat.Type != telebot.ChatGroup && chat.Type != telebot.ChatSuperGroup) {
		return nil
	}
	threadID := msg.ThreadID
	if threadID <= 0 {
		threadID = msg.TopicCreated.ThreadID
	}
	if threadID <= 0 || bc.bindings == nil {
		return nil
	}
	chatID := chat.ID
	userID := safeSenderID(c.Sender())
	if userID == 0 {
		log.Printf("topic created: cannot resolve sender chat=%d thread=%d", chatID, threadID)
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	existing, err := bc.bindings.Get(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
	cancel()
	if err != nil {
		log.Printf("topic created: load binding chat=%d thread=%d: %v", chatID, threadID, err)
		return nil
	}
	if existing != nil {
		return nil
	}

	layout, err := bc.resolveTopicLayout(chatID, userID)
	if err != nil {
		log.Printf("topic created: resolve layout chat=%d thread=%d: %v", chatID, threadID, err)
		return nil
	}

	slug, err := normalizeTopicSlug(msg.TopicCreated.Name)
	if err != nil {
		slug = "topico-" + strconv.Itoa(threadID)
	}
	// A same-named live topic would otherwise reuse this directory and share
	// its project. Suffix with the thread ID before provisioning.
	if topicDirOccupied(filepath.Join(layout.TopicRoot, slug)) {
		slug = topicSlugWithSuffix(slug, threadID)
	}
	cwd, project, err := provisionTopicProject(layout.TopicRoot, slug, topicProjectNameFor(layout.GroupSlug, slug), layout.Workspace)
	if err != nil {
		retrySlug := topicSlugWithSuffix(slug, threadID)
		retryCwd, retryProject, retryErr := provisionTopicProject(layout.TopicRoot, retrySlug, topicProjectNameFor(layout.GroupSlug, retrySlug), layout.Workspace)
		if retryErr != nil {
			log.Printf("topic created: provision failed chat=%d thread=%d slug=%q: %v (retry: %v)", chatID, threadID, slug, err, retryErr)
			bc.notifyTopicCreated(chatID, threadID, "⚠️ Não consegui criar o projeto deste tópico automaticamente. Use `/topic init <slug>` para configurar.")
			return nil
		}
		cwd, project = retryCwd, retryProject
	}

	boundCwd, err := bc.setCurrentCwdWithSource(chatID, threadID, userID, cwd, projectbinding.BindingAuto)
	if err != nil {
		log.Printf("topic created: bind cwd chat=%d thread=%d: %v", chatID, threadID, err)
		bc.notifyTopicCreated(chatID, threadID, "⚠️ Projeto criado em `"+cwd+"`, mas o binding falhou. Use `/cwd` para ajustar.")
		return nil
	}
	cwd = boundCwd
	bc.resetSessionOnProjectChange(chatID, threadID, userID, "", cwd)
	bc.notifyTopicCreated(chatID, threadID, fmt.Sprintf(
		"✅ Projeto do tópico criado automaticamente.\n\nGrupo: `%s`\nWorkspace: `%s`\nProjeto: `%s/%s`\nCaminho: `%s`\n\nUse `/cwd` para apontar para outro projeto.",
		layout.GroupSlug, layout.Workspace, layout.Workspace, project, cwd))
	return nil
}

func topicSlugWithSuffix(slug string, threadID int) string {
	suffix := "-" + strconv.Itoa(threadID)
	max := maxTopicProjectSlugLength - len(suffix)
	if max < 1 {
		return "topico" + suffix
	}
	if len(slug) > max {
		slug = strings.TrimRight(slug[:max], "-")
	}
	if slug == "" {
		slug = "topico"
	}
	return slug + suffix
}

func (bc *BotController) notifyTopicCreated(chatID int64, threadID int, text string) {
	if bc == nil || bc.offline {
		return
	}
	if err := bc.ChatSender().SendWithThread(chatID, threadID, text); err != nil {
		log.Printf("topic created: notify chat=%d thread=%d: %v", chatID, threadID, err)
	}
}

func (bc *BotController) handleGroupCommand(c telebot.Context) error {
	defer bc.confirmMessage(c.Message())
	chatID := c.Chat().ID
	threadID := c.Message().ThreadID
	userID := safeSenderID(c.Sender())

	if c.Chat().Type == telebot.ChatPrivate {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Use `/group init <slug>` dentro do grupo.", threadID)
	}
	if threadID != 0 {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Use `/group init <slug>` no tópico General do grupo.", threadID)
	}
	fields := strings.Fields(strings.TrimSpace(c.Message().Payload))
	if len(fields) != 2 || strings.ToLower(fields[0]) != "init" {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Uso: `/group init <slug>` (ex: `/group init igoreaurelia`).", threadID)
	}
	slug, err := normalizeTopicSlug(fields[1])
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}
	if userID == 0 {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Não foi possível identificar o usuário.", threadID)
	}
	if bc.userStore == nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Perfil de usuário indisponível.", threadID)
	}
	profile, err := bc.userStore.Get(userID)
	if err != nil {
		log.Printf("group init: load profile user=%d: %v", userID, err)
		return SendErrorWithThread(bc.bot, c.Chat(), "Não foi possível carregar seu perfil.", threadID)
	}
	if profile == nil || strings.TrimSpace(profile.DefaultCWD) == "" {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Configure seu `default_cwd` antes de usar `/group init`.", threadID)
	}
	base, err := runtime.ResolveProjectCwd(profile.DefaultCWD)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ default_cwd inválido: "+err.Error(), threadID)
	}

	if bc.bindings != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		existing, err := bc.bindings.Get(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: 0})
		cancel()
		if err != nil {
			log.Printf("group init: load binding chat=%d: %v", chatID, err)
			return SendErrorWithThread(bc.bot, c.Chat(), "Não foi possível consultar o binding do grupo.", threadID)
		}
		if existing != nil {
			existingSlug, _, ok := groupSlugFromCWD(existing.CWD)
			if ok && existingSlug == slug {
				if _, err := os.Stat(filepath.Join(existing.CWD, topicProjectMarkerName)); err == nil {
					return SendTextWithThread(bc.bot, c.Chat(), fmt.Sprintf("✅ Grupo já configurado em `%s`.", existing.CWD), threadID)
				}
			}
			if ok {
				return SendTextWithThread(bc.bot, c.Chat(), fmt.Sprintf("❌ Grupo já configurado com o slug `%s` (`%s`). Use `/cwd --group <path>` para trocar.", existingSlug, existing.CWD), threadID)
			}
			return SendTextWithThread(bc.bot, c.Chat(), fmt.Sprintf("❌ Grupo já tem um binding (`%s`). Remova com `/cwd clear --group` antes de rodar `/group init`.", existing.CWD), threadID)
		}
	}

	workspace, err := bc.topicWorkspace(chatID)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Marker do grupo inválido: "+err.Error(), threadID)
	}
	if topicDirOccupied(filepath.Join(base, groupsDirName, slug, generalDirName)) {
		return SendTextWithThread(bc.bot, c.Chat(), fmt.Sprintf("❌ Já existe um projeto de grupo com o slug `%s`. Escolha outro slug.", slug), threadID)
	}
	cwd, project, err := provisionGroupProject(base, slug, workspace)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ "+err.Error(), threadID)
	}
	oldCwd := bc.currentCwdForContext(chatID, 0, userID, false)
	boundCwd, err := bc.setCurrentCwd(chatID, 0, userID, cwd)
	if err != nil {
		return SendTextWithThread(bc.bot, c.Chat(), "❌ Diretório criado, mas o binding falhou: "+err.Error(), threadID)
	}
	cwd = boundCwd
	bc.resetSessionOnProjectChange(chatID, 0, userID, oldCwd, cwd)
	reply := fmt.Sprintf("✅ Grupo inicializado.\n\nWorkspace: `%s`\nProjeto: `%s/%s`\nCaminho: `%s`\n\nNovos tópicos serão criados em `%s`.", workspace, workspace, project, cwd, filepath.Join(base, groupsDirName, slug, topicsDirName))
	return SendTextWithThread(bc.bot, c.Chat(), reply, threadID)
}
