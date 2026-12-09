package telegram

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/internal/users"
)

func TestNormalizeTopicSlug(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want string
	}{
		{"Finanças", "financas"},
		{"Home Brewing", "home-brewing"},
		{"UPPER_CASE", "upper-case"},
		{"  home--brewing  ", "home-brewing"},
		{"HomeAssistant", "homeassistant"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := normalizeTopicSlug(tc.raw)
			if err != nil {
				t.Fatalf("normalizeTopicSlug(%q): %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("normalizeTopicSlug(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNormalizeTopicSlugRejectsUnsafeValues(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "   ", "../evil", "a/b", `a\b`, "a..b", "!!!", "topic/../../etc"} {
		t.Run(raw, func(t *testing.T) {
			if got, err := normalizeTopicSlug(raw); err == nil {
				t.Fatalf("normalizeTopicSlug(%q) = %q, want error", raw, got)
			}
		})
	}
}

func TestGroupSlugFromCWD(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cwd      string
		wantSlug string
		wantRoot string
		ok       bool
	}{
		{"/home/u/Aurelia/groups/igoreaurelia/general", "igoreaurelia", "/home/u/Aurelia/groups/igoreaurelia", true},
		{"/home/u/Aurelia/groups/igoreaurelia", "igoreaurelia", "/home/u/Aurelia/groups/igoreaurelia", true},
		{"/groups/topico", "topico", "/groups/topico", true},
		{"/home/u/Aurelia", "", "", false},
		{"/home/u/Aurelia/groups/BadSlug/general", "", "", false},
		{"relative/groups/foo", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.cwd, func(t *testing.T) {
			slug, root, ok := groupSlugFromCWD(tc.cwd)
			if ok != tc.ok || slug != tc.wantSlug {
				t.Fatalf("groupSlugFromCWD(%q) = (%q,%q,%v), want (%q,%q,%v)", tc.cwd, slug, root, ok, tc.wantSlug, tc.wantRoot, tc.ok)
			}
			if ok && filepath.Clean(root) != filepath.Clean(tc.wantRoot) {
				t.Fatalf("root = %q, want %q", root, tc.wantRoot)
			}
		})
	}
}

func TestFallbackGroupSlug(t *testing.T) {
	t.Parallel()
	if got := fallbackGroupSlug(-1003748894639); got != "g1003748894639" {
		t.Fatalf("fallbackGroupSlug = %q", got)
	}
}

func TestTopicSlugWithSuffix(t *testing.T) {
	t.Parallel()
	if got := topicSlugWithSuffix("finance", 2871); got != "finance-2871" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("a", maxTopicProjectSlugLength)
	got := topicSlugWithSuffix(long, 2871)
	if len(got) > maxTopicProjectSlugLength {
		t.Fatalf("slug %q exceeds max length %d", got, maxTopicProjectSlugLength)
	}
	if !strings.HasSuffix(got, "-2871") {
		t.Fatalf("slug %q missing suffix", got)
	}
}

func TestProvisionTopicProjectCreatesMarkerAndIsIdempotent(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	dir, project, err := provisionTopicProject(topicRoot, "finance", "aurelia-igoreaurelia-finance", "personal")
	if err != nil {
		t.Fatalf("provisionTopicProject: %v", err)
	}
	if want := filepath.Join(topicRoot, "finance"); dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	if project != "aurelia-igoreaurelia-finance" {
		t.Fatalf("project = %q, want aurelia-igoreaurelia-finance", project)
	}
	marker := filepath.Join(dir, topicProjectMarkerName)
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `workspace = "personal"`) || !strings.Contains(content, `project = "aurelia-igoreaurelia-finance"`) {
		t.Fatalf("marker missing scope: %s", content)
	}
	if !strings.Contains(content, "[capture]") || !strings.Contains(content, "~/.ssh/**") {
		t.Fatalf("marker missing capture exclusions: %s", content)
	}

	againDir, againProject, err := provisionTopicProject(topicRoot, "finance", "aurelia-igoreaurelia-finance", "personal")
	if err != nil {
		t.Fatalf("idempotent provisionTopicProject: %v", err)
	}
	if againDir != dir || againProject != project {
		t.Fatalf("second call = (%q,%q), want (%q,%q)", againDir, againProject, dir, project)
	}
}

func TestProvisionTopicProjectRejectsExistingUnmarkedDirectory(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	dir := filepath.Join(topicRoot, "legacy")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provisionTopicProject(topicRoot, "legacy", "aurelia-igoreaurelia-legacy", "personal"); err == nil {
		t.Fatal("expected error for existing unmarked directory")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "existing.txt")); err != nil || string(data) != "keep" {
		t.Fatalf("existing file was modified: %v %q", err, data)
	}
}

func TestProvisionTopicProjectRejectsDifferentProject(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	dir := filepath.Join(topicRoot, "finance")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	marker := `workspace = "personal"
project = "aurelia-other"
`
	if err := os.WriteFile(filepath.Join(dir, topicProjectMarkerName), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provisionTopicProject(topicRoot, "finance", "aurelia-igoreaurelia-finance", "personal"); err == nil {
		t.Fatal("expected error for a topic already bound to another project")
	}
}

func TestProvisionTopicProjectRejectsRelativeRoot(t *testing.T) {
	t.Parallel()
	if _, _, err := provisionTopicProject("relative/base", "finance", "aurelia-igoreaurelia-finance", "personal"); err == nil {
		t.Fatal("expected error for relative root")
	}
}

func TestProvisionGroupProject(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	dir, project, err := provisionGroupProject(base, "igoreaurelia", "personal")
	if err != nil {
		t.Fatalf("provisionGroupProject: %v", err)
	}
	if want := filepath.Join(base, groupsDirName, "igoreaurelia", generalDirName); dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	if project != "aurelia-igoreaurelia-general" {
		t.Fatalf("project = %q", project)
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", dir, err)
	}
	return resolved
}

func newBindingStore(t *testing.T) *projectbinding.SQLiteStore {
	t.Helper()
	store, err := projectbinding.NewSQLiteStore(filepath.Join(t.TempDir(), "bindings.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func seedGroupGeneral(t *testing.T, store projectbinding.Store, chatID int64, base, groupSlug string) string {
	t.Helper()
	cwd, _, err := provisionGroupProject(base, groupSlug, "personal")
	if err != nil {
		t.Fatalf("provisionGroupProject: %v", err)
	}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: chatID, ThreadID: 0},
		CWD:         cwd,
		ProjectSlug: runtime.ProjectSlug(cwd),
		Source:      projectbinding.BindingManual,
		CreatedBy:   1,
	}); err != nil {
		t.Fatalf("set group binding: %v", err)
	}
	return cwd
}

func TestResolveTopicLayoutUsesStructuredGroup(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	bc := &BotController{bindings: store}

	layout, err := bc.resolveTopicLayout(-100, 1)
	if err != nil {
		t.Fatalf("resolveTopicLayout: %v", err)
	}
	wantRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	if layout.GroupSlug != "igoreaurelia" || layout.TopicRoot != wantRoot || layout.Workspace != "personal" {
		t.Fatalf("layout = %+v, want slug=igoreaurelia root=%q workspace=personal", layout, wantRoot)
	}
}

func TestResolveTopicLayoutFallsBackToDefaultCWD(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	userStore := users.NewStore(users.NewResolver(t.TempDir()))
	if err := userStore.Save(&users.Profile{UserID: 7, Name: "Test", DefaultCWD: base}); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	bc := &BotController{bindings: store, userStore: userStore}

	layout, err := bc.resolveTopicLayout(-100, 7)
	if err != nil {
		t.Fatalf("resolveTopicLayout: %v", err)
	}
	wantRoot := filepath.Join(base, groupsDirName, "g100", topicsDirName)
	if layout.GroupSlug != "g100" || layout.TopicRoot != wantRoot {
		t.Fatalf("layout = %+v, want slug=g100 root=%q", layout, wantRoot)
	}
}

func newTopicCreatedContext(chatID int64, threadID int, senderID int64, name string) *testTelegramContext {
	ctx := newTestTelegramContext(chatID, threadID, senderID, "")
	ctx.chat.Type = telebot.ChatSuperGroup
	ctx.message.TopicCreated = &telebot.Topic{Name: name, ThreadID: threadID}
	return ctx
}

func TestHandleTopicCreatedProvisionsGroupScopedProject(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	bc := &BotController{bindings: store, offline: true}

	ctx := newTopicCreatedContext(-100, 2875, 50929027, "Finanças")
	if err := bc.handleTopicCreated(ctx); err != nil {
		t.Fatalf("handleTopicCreated: %v", err)
	}

	dir := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName, "financas")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("topic dir missing: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(dir, topicProjectMarkerName))
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if !strings.Contains(string(marker), `project = "aurelia-igoreaurelia-financas"`) {
		t.Fatalf("unexpected marker: %s", marker)
	}
	binding, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875})
	if err != nil || binding == nil {
		t.Fatalf("binding missing: %v", err)
	}
	if binding.CWD != dir {
		t.Fatalf("binding cwd = %q, want %q", binding.CWD, dir)
	}
	if binding.Source != projectbinding.BindingAuto {
		t.Fatalf("binding source = %q, want %q", binding.Source, projectbinding.BindingAuto)
	}
}

func TestHandleTopicCreatedDoesNotShareSameNameProjects(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	bc := &BotController{bindings: store, offline: true}

	if err := bc.handleTopicCreated(newTopicCreatedContext(-100, 2875, 50929027, "Finance")); err != nil {
		t.Fatalf("first handleTopicCreated: %v", err)
	}
	if err := bc.handleTopicCreated(newTopicCreatedContext(-100, 2876, 50929027, "Finance")); err != nil {
		t.Fatalf("second handleTopicCreated: %v", err)
	}

	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	firstDir := filepath.Join(topicRoot, "finance")
	secondDir := filepath.Join(topicRoot, "finance-2876")
	for _, dir := range []string{firstDir, secondDir} {
		if _, err := os.Stat(filepath.Join(dir, topicProjectMarkerName)); err != nil {
			t.Fatalf("marker missing in %q: %v", dir, err)
		}
	}
	first, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875})
	if err != nil || first == nil || first.CWD != firstDir {
		t.Fatalf("first binding = %+v err=%v", first, err)
	}
	second, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2876})
	if err != nil || second == nil || second.CWD != secondDir {
		t.Fatalf("second binding = %+v err=%v", second, err)
	}
	marker, err := os.ReadFile(filepath.Join(secondDir, topicProjectMarkerName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(marker), `project = "aurelia-igoreaurelia-finance-2876"`) {
		t.Fatalf("second topic should get its own project, marker=%s", marker)
	}
}

func TestHandleTopicCreatedIsNoOpWhenBindingExists(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	existing := filepath.Join(base, "legacy-topic")
	if err := os.MkdirAll(existing, 0755); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875},
		CWD:         existing,
		ProjectSlug: runtime.ProjectSlug(existing),
		Source:      projectbinding.BindingManual,
	}); err != nil {
		t.Fatal(err)
	}
	bc := &BotController{bindings: store, offline: true}

	ctx := newTopicCreatedContext(-100, 2875, 50929027, "Finanças")
	if err := bc.handleTopicCreated(ctx); err != nil {
		t.Fatalf("handleTopicCreated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName, "financas")); !os.IsNotExist(err) {
		t.Fatalf("handler must not provision when a binding exists, stat err=%v", err)
	}
}

func TestHandleTopicCreatedFallsBackToThreadSlug(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	bc := &BotController{bindings: store, offline: true}

	ctx := newTopicCreatedContext(-100, 2875, 50929027, "🚀")
	if err := bc.handleTopicCreated(ctx); err != nil {
		t.Fatalf("handleTopicCreated: %v", err)
	}
	dir := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName, "topico-2875")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fallback topic dir missing: %v", err)
	}
}

func TestHandleTopicCreatedRetriesOnCollision(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	if _, _, err := provisionTopicProject(topicRoot, "finance", "aurelia-igoreaurelia-other", "personal"); err != nil {
		t.Fatalf("seed collision: %v", err)
	}
	bc := &BotController{bindings: store, offline: true}

	ctx := newTopicCreatedContext(-100, 2875, 50929027, "Finance")
	if err := bc.handleTopicCreated(ctx); err != nil {
		t.Fatalf("handleTopicCreated: %v", err)
	}
	dir := filepath.Join(topicRoot, "finance-2875")
	marker, err := os.ReadFile(filepath.Join(dir, topicProjectMarkerName))
	if err != nil {
		t.Fatalf("retry dir missing: %v", err)
	}
	if !strings.Contains(string(marker), `project = "aurelia-igoreaurelia-finance-2875"`) {
		t.Fatalf("unexpected retry marker: %s", marker)
	}
}

func TestExistingTopicBindingReusesLegacyPath(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	legacy := filepath.Join(base, topicsDirName, "finance")
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, topicProjectMarkerName), []byte("workspace = \"personal\"\nproject = \"aurelia-finance\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875},
		CWD:         legacy,
		ProjectSlug: runtime.ProjectSlug(legacy),
		Source:      projectbinding.BindingManual,
	}); err != nil {
		t.Fatal(err)
	}
	bc := &BotController{bindings: store}

	found, err := bc.existingTopicBinding(-100, 2875, "finance")
	if err != nil || found == nil || found.CWD != legacy {
		t.Fatalf("existingTopicBinding = %+v, err=%v", found, err)
	}
	if found, err := bc.existingTopicBinding(-100, 2875, "other"); err != nil || found != nil {
		t.Fatalf("different slug should not reuse, got %+v err=%v", found, err)
	}
}

func TestHandleTopicCommandReusesExistingBinding(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	legacy := filepath.Join(base, topicsDirName, "finance")
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, topicProjectMarkerName), []byte("workspace = \"personal\"\nproject = \"aurelia-finance\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875},
		CWD:         legacy,
		ProjectSlug: runtime.ProjectSlug(legacy),
		Source:      projectbinding.BindingManual,
	}); err != nil {
		t.Fatal(err)
	}
	bc := &BotController{bindings: store, bot: newOfflineTestBot(t), offline: true}

	ctx := newTestTelegramContext(-100, 2875, 1, "")
	ctx.chat.Type = telebot.ChatSuperGroup
	ctx.message.Text = "/topic init finance"
	ctx.message.Payload = "init finance"
	_ = bc.handleTopicCommand(ctx)

	binding, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875})
	if err != nil || binding == nil || binding.CWD != legacy {
		t.Fatalf("binding moved: %+v err=%v", binding, err)
	}
}

func TestHandleTopicCommandCreatesGroupScopedProject(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	bc := &BotController{bindings: store, bot: newOfflineTestBot(t), offline: true}

	ctx := newTestTelegramContext(-100, 2875, 1, "")
	ctx.chat.Type = telebot.ChatSuperGroup
	ctx.message.Text = "/topic init finance"
	ctx.message.Payload = "init finance"
	_ = bc.handleTopicCommand(ctx)

	dir := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName, "finance")
	binding, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875})
	if err != nil || binding == nil {
		t.Fatalf("binding missing: %v", err)
	}
	if binding.CWD != dir {
		t.Fatalf("binding cwd = %q, want %q", binding.CWD, dir)
	}
	marker, err := os.ReadFile(filepath.Join(dir, topicProjectMarkerName))
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if !strings.Contains(string(marker), `project = "aurelia-igoreaurelia-finance"`) {
		t.Fatalf("unexpected marker: %s", marker)
	}
}

func TestHandleTopicCommandRejectsOccupiedSlug(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	seedGroupGeneral(t, store, -100, base, "igoreaurelia")
	topicRoot := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName)
	if _, _, err := provisionTopicProject(topicRoot, "finance", "aurelia-igoreaurelia-finance", "personal"); err != nil {
		t.Fatalf("seed topic: %v", err)
	}
	bc := &BotController{bindings: store, bot: newOfflineTestBot(t), offline: true}

	ctx := newTestTelegramContext(-100, 2875, 1, "")
	ctx.chat.Type = telebot.ChatSuperGroup
	ctx.message.Text = "/topic init finance"
	ctx.message.Payload = "init finance"
	_ = bc.handleTopicCommand(ctx)

	if binding, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 2875}); err != nil || binding != nil {
		t.Fatalf("occupied slug must not bind another topic, got %+v err=%v", binding, err)
	}
}

func TestHandleGroupCommandCreatesGroupProject(t *testing.T) {
	t.Parallel()
	base := realTempDir(t)
	store := newBindingStore(t)
	userStore := users.NewStore(users.NewResolver(t.TempDir()))
	if err := userStore.Save(&users.Profile{UserID: 7, Name: "Test", DefaultCWD: base}); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	bc := &BotController{bindings: store, userStore: userStore, bot: newOfflineTestBot(t), offline: true}

	ctx := newTestTelegramContext(-100, 0, 7, "")
	ctx.chat.Type = telebot.ChatSuperGroup
	ctx.message.Text = "/group init igoreaurelia"
	ctx.message.Payload = "init igoreaurelia"
	_ = bc.handleGroupCommand(ctx)

	dir := filepath.Join(base, groupsDirName, "igoreaurelia", generalDirName)
	binding, err := store.Get(context.Background(), projectbinding.ConversationKey{ChatID: -100, ThreadID: 0})
	if err != nil || binding == nil {
		t.Fatalf("binding missing: %v", err)
	}
	if binding.CWD != dir {
		t.Fatalf("binding cwd = %q, want %q", binding.CWD, dir)
	}
	marker, err := os.ReadFile(filepath.Join(dir, topicProjectMarkerName))
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if !strings.Contains(string(marker), `project = "aurelia-igoreaurelia-general"`) {
		t.Fatalf("unexpected marker: %s", marker)
	}
}
