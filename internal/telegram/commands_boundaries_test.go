package telegram

// commands_boundaries_test.go pins the observable contract of command
// recognition and dispatch across the domain split of commands.go (OpenSpec
// change telegram-command-boundaries). Every test here must pass both before
// and after the move: it fails if matching, normalization, guard order, error
// sanitization or per-domain response bodies change.

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"path/filepath"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/session"
	"github.com/igormaneschy/aurelia/internal/users"
)

// TestCommandDispatchContractMatching pins MatchCommand deterministic
// recognition: rule precedence, @botname stripping, the narrative heuristic
// and uncovered command surfaces. Complements TestMatch (broad phrase table)
// with order-sensitive cases: reordering commandRules flips these.
func TestCommandDispatchContractMatching(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want *CommandType
	}{
		// Precedence: explain_profile rules run before the generic /mode and
		// /perfil substring rules — reordering flips these to CmdSetMode.
		{name: "mode explain beats mode set", text: "/mode explain coder", want: cmdPtr(CmdExplainProfile)},
		{name: "modo explain beats modo set", text: "/modo explain dev", want: cmdPtr(CmdExplainProfile)},
		{name: "perfil explain beats perfil set", text: "/perfil explain dev", want: cmdPtr(CmdExplainProfile)},

		// Precedence: cron list/cancel rules are checked before cron create.
		{name: "meus agendamentos is list not create", text: "meus agendamentos", want: cmdPtr(CmdCronList)},
		{name: "lista agendamentos is list not create", text: "lista agendamentos", want: cmdPtr(CmdCronList)},
		{name: "cancela agendamento not create", text: "cancela o agendamento abc123", want: cmdPtr(CmdCronCancel)},
		{name: "remove lembrete not create", text: "remove o lembrete de hoje", want: cmdPtr(CmdCronCancel)},
		{name: "exclui agendamento not create", text: "exclui agendamento abc123", want: cmdPtr(CmdCronCancel)},

		// Exact "status" and the memory phrases are disjoint exact rules.
		{name: "bare status", text: "status", want: cmdPtr(CmdStatus)},
		{name: "status da memoria is memory not status", text: "status da memoria", want: cmdPtr(CmdMemoryStatus)},
		{name: "memory status", text: "memory status", want: cmdPtr(CmdMemoryStatus)},

		// recover_delivery: confirm-exact rule and bare substring rule.
		{name: "recuperar confirmar exact", text: "/recuperar confirmar", want: cmdPtr(CmdRecoverDelivery)},
		{name: "confirmar reenvio exact", text: "confirmar reenvio", want: cmdPtr(CmdRecoverDelivery)},
		{name: "recuperar substring", text: "/recuperar", want: cmdPtr(CmdRecoverDelivery)},
		{name: "recuperar entrega substring", text: "recuperar entrega", want: cmdPtr(CmdRecoverDelivery)},
		{name: "retomar a entrega substring", text: "retomar a entrega", want: cmdPtr(CmdRecoverDelivery)},

		// @botname stripping feeds the same rules (group/topic chats).
		{name: "recuperar with botname", text: "/recuperar@ManeDev_bot", want: cmdPtr(CmdRecoverDelivery)},
		{name: "mode explain with botname", text: "/mode@ManeDev_bot explain dev", want: cmdPtr(CmdExplainProfile)},

		// Debug/users/forget exact surfaces.
		{name: "debug last slash", text: "/debug last", want: cmdPtr(CmdDebugLast)},
		{name: "debug status exact", text: "debug status", want: cmdPtr(CmdDebugLast)},
		{name: "ultima execucao exact", text: "ultima execucao", want: cmdPtr(CmdDebugLast)},
		{name: "debug run slash", text: "/debug run 01HXABCD1234", want: cmdPtr(CmdDebugRun)},
		{name: "debug errors slash", text: "/debug errors", want: cmdPtr(CmdDebugErrors)},
		{name: "ultimos erros exact", text: "ultimos erros", want: cmdPtr(CmdDebugErrors)},
		{name: "users exact", text: "users", want: cmdPtr(CmdUsers)},
		{name: "usuarios exact", text: "usuarios", want: cmdPtr(CmdUsers)},
		{name: "lista usuarios exact", text: "lista usuarios", want: cmdPtr(CmdUsers)},
		{name: "forget-me exact", text: "forget-me", want: cmdPtr(CmdForgetMe)},
		{name: "esquecer exact", text: "esquecer", want: cmdPtr(CmdForgetMe)},

		// Model set/refresh surfaces.
		{name: "model slash set", text: "/model gpt-5", want: cmdPtr(CmdSetModel)},
		{name: "muda modelo set", text: "muda modelo para gpt-5", want: cmdPtr(CmdSetModel)},
		{name: "atualiza modelos refresh", text: "atualiza modelos", want: cmdPtr(CmdRefreshModels)},
		{name: "atualiza a lista refresh", text: "atualiza a lista", want: cmdPtr(CmdRefreshModels)},

		// Narrative heuristic: 2+ significant words (3+ chars) before a
		// substring phrase suppress the match; a short prefix keeps it.
		{name: "narrative agende", text: "preciso que agende uma revisao", want: nil},
		{name: "narrative me lembra", text: "eu pedi pra ele me lembra de mim", want: nil},
		{name: "narrative nova conversa", text: "quero uma nova conversa amanhã", want: nil},
		{name: "short prefix keeps match", text: "ok me lembra das 15h", want: cmdPtr(CmdCronCreate)},

		// "/model" alone is not matched here — the /model slash wiring lives
		// in bot_middleware, not in MatchCommand.
		{name: "bare model slash unmatched", text: "/model", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := MatchCommand(tt.text)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("MatchCommand(%q) = %v, want nil", tt.text, got.Type)
				}
				return
			}
			if got == nil {
				t.Fatalf("MatchCommand(%q) = nil, want %v", tt.text, *tt.want)
			}
			if got.Type != *tt.want {
				t.Fatalf("MatchCommand(%q).Type = %v, want %v", tt.text, got.Type, *tt.want)
			}
		})
	}
}

// TestCommandDispatchContractMatching_PreservesOriginalText pins that a match
// carries the untouched original message text: handlers (cron job-ID
// extraction, model name extraction, run-ID extraction) parse cmd.Text, so
// normalization must not leak into it.
func TestCommandDispatchContractMatching_PreservesOriginalText(t *testing.T) {
	t.Parallel()

	cases := []string{
		"Agenda amanhã às 10h revisar",
		"/mode@ManeDev_bot developer",
		"Cancela o agendamento ABC123",
	}
	for _, text := range cases {
		got := MatchCommand(text)
		if got == nil {
			t.Fatalf("MatchCommand(%q) = nil, want a match", text)
		}
		if got.Text != text {
			t.Fatalf("MatchCommand(%q).Text = %q, want original text preserved", text, got.Text)
		}
	}
}

// --- Task 1.2: owner guard + observable error contracts ---

// TestCommandDispatchContractOwnerGuard pins that a non-owner receives the
// same denial with no side effects: cmdSetModel refuses before touching the
// model catalog or the session store, cmdUsers refuses before listing users,
// and isOwner resolves via config fallback then the user store profile.
func TestCommandDispatchContractOwnerGuard(t *testing.T) {
	t.Parallel()

	t.Run("cmdSetModel non-owner denied without side effects", func(t *testing.T) {
		t.Parallel()
		lister := &fakeModelLister{models: [][]bridge.ModelInfo{{{Provider: "openai", ID: "gpt-5"}}}}
		sessions := session.NewStore()
		sessions.SetSession(42, 0, 999, "/tmp/keep.jsonl")
		bc := &BotController{
			config:      &config.AppConfig{DefaultOwnerUserID: 42, Providers: map[string]config.ProviderConfig{}},
			modelLister: lister,
			sessions:    sessions,
		}
		c := newTestTelegramContext(42, 0, 999, "")

		reply, err := bc.cmdSetModel(c, "/model gpt-5")
		if err != nil {
			t.Fatalf("cmdSetModel() error = %v", err)
		}
		if reply != "Permissão negada. Apenas o owner pode trocar o modelo." {
			t.Fatalf("denial reply = %q", reply)
		}
		if lister.calls != 0 {
			t.Fatalf("denied cmdSetModel consulted the model catalog %d times", lister.calls)
		}
		if got := sessions.GetSession(42, 0, 999); got != "/tmp/keep.jsonl" {
			t.Fatalf("denied cmdSetModel mutated the session store: %q", got)
		}
	})

	t.Run("cmdUsers non-owner denied without listing", func(t *testing.T) {
		t.Parallel()
		store := newTestUserStore(t)
		if err := store.Save(&users.Profile{UserID: 42, Name: "Igor", Language: "pt", IsOwner: true, OnboardedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		bc := &BotController{
			config:    &config.AppConfig{DefaultOwnerUserID: 42, Providers: map[string]config.ProviderConfig{}},
			userStore: store,
		}
		c := newTestTelegramContext(42, 0, 999, "")

		reply, err := bc.cmdUsers(c)
		if err != nil {
			t.Fatalf("cmdUsers() error = %v", err)
		}
		if reply != "Permissão negada." {
			t.Fatalf("denial reply = %q", reply)
		}
		if strings.Contains(reply, "Igor") {
			t.Fatalf("denied cmdUsers leaked the user list: %q", reply)
		}
	})

	t.Run("isOwner resolution order", func(t *testing.T) {
		t.Parallel()
		store := newTestUserStore(t)
		if err := store.Save(&users.Profile{UserID: 777, Name: "Ana", Language: "pt", IsOwner: true}); err != nil {
			t.Fatal(err)
		}

		configOwner := &BotController{config: &config.AppConfig{DefaultOwnerUserID: 42}}
		if !configOwner.isOwner(newTestTelegramContext(42, 0, 42, "")) {
			t.Fatal("config owner fallback must resolve as owner")
		}
		if configOwner.isOwner(newTestTelegramContext(42, 0, 43, "")) {
			t.Fatal("non-owner sender must not resolve as owner via config fallback")
		}

		storeOwner := &BotController{userStore: store}
		if !storeOwner.isOwner(newTestTelegramContext(42, 0, 777, "")) {
			t.Fatal("user store IsOwner profile must resolve as owner")
		}
		if storeOwner.isOwner(newTestTelegramContext(42, 0, 43, "")) {
			t.Fatal("sender without profile must not resolve as owner")
		}
	})
}

// TestCommandDispatchContractErrorRedacted pins the error contract of the
// dispatch path: handler errors propagate wrapped (cause preserved for the
// user-visible "Erro ao executar comando: %v" message) and the sanitizers
// used by the dispatch log and status output remove credentials.
func TestCommandDispatchContractErrorRedacted(t *testing.T) {
	t.Parallel()

	t.Run("menu list failure stays friendly, hides internals", func(t *testing.T) {
		t.Parallel()
		service := &fakeCronCommandService{listErr: errors.New("boom interno")}
		bc := &BotController{
			config:      &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			cronHandler: NewCronCommandHandler(service),
		}
		c := newTestTelegramContext(42, 0, 1001, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.sendCronMenu(c, 0, false); err != nil {
			t.Fatal(err)
		}
		if len(c.sentTexts) == 0 || !strings.Contains(c.sentTexts[0], "Não foi possível listar") {
			t.Fatalf("menu list failure reply = %v", c.sentTexts)
		}
		if strings.Contains(strings.Join(c.sentTexts, "|"), "boom interno") {
			t.Fatal("internal error detail must not reach the user")
		}
	})

	t.Run("dispatch log sanitizer removes credentials", func(t *testing.T) {
		t.Parallel()
		// handleCommand logs pipelinepkg.RedactSecrets(err.Error()) — the
		// same sanitizer must scrub the credential classes below.
		secret := "Authorization: Bearer abc123secrettokenXYZ plus sk-" + strings.Repeat("a", 24) + " plus ghp_" + strings.Repeat("b", 36)
		redacted := pipelinepkg.RedactSecrets(secret)
		for _, forbidden := range []string{"abc123secrettokenXYZ", "sk-" + strings.Repeat("a", 24), "ghp_" + strings.Repeat("b", 36)} {
			if strings.Contains(redacted, forbidden) {
				t.Fatalf("RedactSecrets leaked %q: %q", forbidden, redacted)
			}
		}
		if !strings.Contains(redacted, "REDACTED") {
			t.Fatalf("expected redaction markers, got %q", redacted)
		}
	})

	t.Run("status redactor removes credentials", func(t *testing.T) {
		t.Parallel()
		// Literals split via strings.Repeat/concat so the fixture does not match
		// secret scanners (fake credentials, never real).
		ghpFake := "ghp_" + strings.Repeat("c", 36)
		akiaFake := "AKIA" + "ABCDEFGHIJKLMNOP"
		secret := "token " + ghpFake + " Authorization: Bearer secret123 " + akiaFake
		redacted := statusRedactSecrets(secret)
		for _, forbidden := range []string{ghpFake, "secret123", akiaFake} {
			if strings.Contains(redacted, forbidden) {
				t.Fatalf("statusRedactSecrets leaked %q: %q", forbidden, redacted)
			}
		}
	})
}

// --- Task 1.3: per-domain response contracts (post-AUR-107 bodies) ---

// TestCommandDomainResponsesContract pins the observable response bodies of
// each command domain: status (including the private/group CWD scope from
// AUR-107), memory/checkpoint, cron creation, model ordering, profile mode
// and debug formatting. Reuses the package fixtures (fakeCronCommandService,
// fakeModelLister, continuityFakeProvider, newTestTelegramContext) and does
// not repeat scenarios already covered by commands_test.go,
// status_default_cwd_test.go or model_security_test.go.
func TestCommandDomainResponsesContract(t *testing.T) {
	t.Parallel()

	t.Run("status exact body with active session", func(t *testing.T) {
		t.Parallel()
		sessions := session.NewStore()
		sessions.SetCwd(42, 0, "/repo/aurelia")
		sessions.SetSession(42, 0, 123, "/tmp/s.jsonl")
		bc := &BotController{
			config:   &config.AppConfig{DefaultModel: "kimi-k2-thinking", Providers: map[string]config.ProviderConfig{}},
			sessions: sessions,
		}

		reply, err := bc.cmdStatus(42, 0, 123, true)
		if err != nil {
			t.Fatalf("cmdStatus() error = %v", err)
		}
		want := "**Status da Aurelia**\n\n" +
			"🧠 Processador: **desligado**\n" +
			"🤖 Perfis disponíveis: **0**\n" +
			"⚙️ Modelo: **kimi-k2-thinking**\n" +
			"📂 Diretório: `/repo/aurelia`\n" +
			"💬 Sessão: conversa ativa"
		if reply != want {
			t.Fatalf("status body = %q, want %q", reply, want)
		}
	})

	t.Run("status exact body idle PI default", func(t *testing.T) {
		t.Parallel()
		bc := &BotController{
			config:   &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			sessions: session.NewStore(),
		}

		reply, err := bc.cmdStatus(42, 0, 123, true)
		if err != nil {
			t.Fatalf("cmdStatus() error = %v", err)
		}
		want := "**Status da Aurelia**\n\n" +
			"🧠 Processador: **desligado**\n" +
			"🤖 Perfis disponíveis: **0**\n" +
			"⚙️ Modelo: **PI default**\n" +
			"💬 Sessão: nenhuma conversa ativa no momento"
		if reply != want {
			t.Fatalf("status body = %q, want %q", reply, want)
		}
	})

	t.Run("memory status exact body with bound project", func(t *testing.T) {
		t.Parallel()
		repoDir := writeTelegramContinuityProject(t)
		if _, err := filepath.EvalSymlinks(repoDir); err != nil {
			t.Fatal(err)
		}
		bc := &BotController{
			config:         &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			sessions:       session.NewStore(),
			userStore:      newUserStoreWithDefaultCWD(t, repoDir),
			memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true, Pages: 3, Observations: 4, Sessions: 5, PendingHandoffs: 0, Degraded: false}},
		}

		reply, err := bc.cmdMemoryStatus(42, 0, 1, true)
		if err != nil {
			t.Fatalf("cmdMemoryStatus() error = %v", err)
		}
		want := "🧠 **Memory — ai-memory**\n\n" +
			"Project: `personal/aurelia`\n" +
			"Pages: 3\nObservations: 4\nSessions: 5\nPending handoffs: 0\nDegraded: false\n" +
			"📭 Sem contexto de retomada · projeto `personal/aurelia`"
		if reply != want {
			t.Fatalf("memory body = %q, want %q", reply, want)
		}
	})

	t.Run("memory status unbound denial", func(t *testing.T) {
		t.Parallel()
		bc := &BotController{
			config:         &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			sessions:       session.NewStore(),
			memoryProvider: continuityFakeProvider{},
		}

		reply, err := bc.cmdMemoryStatus(42, 0, 1, true)
		if err != nil {
			t.Fatalf("cmdMemoryStatus() error = %v", err)
		}
		want := "🧠 **Memory — ai-memory**\n\nNo ai-memory project is bound for this conversation. Use `/cwd` to bind a project."
		if reply != want {
			t.Fatalf("memory denial = %q, want %q", reply, want)
		}
	})

	t.Run("checkpoint fixed message", func(t *testing.T) {
		t.Parallel()
		bc := &BotController{config: &config.AppConfig{Providers: map[string]config.ProviderConfig{}}}

		reply, err := bc.cmdMemoryCheckpoint(42, 0, 1, true, "memory checkpoint trabalhando em X")
		if err != nil {
			t.Fatalf("cmdMemoryCheckpoint() error = %v", err)
		}
		want := "🧠 ai-memory mode: local checkpoints are replaced by ai-memory handoff/session pages. Ask the assistant to save a durable page or use the memory tools."
		if reply != want {
			t.Fatalf("checkpoint reply = %q, want %q", reply, want)
		}
	})

	t.Run("cron create fast path reply and effect", func(t *testing.T) {
		t.Parallel()
		next := time.Now().Add(time.Hour)
		service := &fakeCronCommandService{jobs: []cron.CronJob{{
			ID: "job-recurring-1", OwnerUserID: "1001", TargetChatID: 42,
			ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "revisar emails", NextRunAt: &next,
		}}}
		sessions := session.NewStore()
		sessions.SetCwd(42, 0, "/repo/cron")
		bc := &BotController{
			config:      &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			cronHandler: NewCronCommandHandler(service),
			sessions:    sessions,
		}
		c := newTestTelegramContext(42, 0, 1001, "")

		// The confirmation flow sends the single reply itself; the dispatch
		// return stays empty so no second message is sent.
		reply, err := bc.cmdCronCreate(c, "agenda todo dia às 9h revisar emails", false)
		if err != nil {
			t.Fatalf("cmdCronCreate() error = %v", err)
		}
		if reply != "" {
			t.Fatalf("cron create reply = %q, want empty (confirmation flow sent it)", reply)
		}
		if len(service.addRecurringCalls) != 1 {
			t.Fatalf("expected 1 AddRecurringJob call, got %d", len(service.addRecurringCalls))
		}
		if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "aguardando ativação") {
			t.Fatalf("pending confirmation not sent exactly once: %#v", c.sentTexts)
		}
		call := service.addRecurringCalls[0]
		if call.userID != "1001" || call.chatID != 42 || call.threadID != 0 {
			t.Fatalf("unexpected job scope: %+v", call)
		}
		if call.expr != "0 9 * * *" || call.prompt != "revisar emails" || call.cwd != "/repo/cron" || call.tzName != "" {
			t.Fatalf("unexpected job params: %+v", call)
		}
		if !reflect.DeepEqual(call.grant, cron.CapabilityGrant{}) {
			t.Fatalf("unexpected capability grant: %+v", call.grant)
		}
	})

	t.Run("cron menu denied without handler", func(t *testing.T) {
		t.Parallel()
		bc := &BotController{config: &config.AppConfig{Providers: map[string]config.ProviderConfig{}}}
		c := newTestTelegramContext(42, 0, 1001, "")
		c.chat.Type = telebot.ChatPrivate

		if err := bc.sendCronMenu(c, 0, false); err != nil {
			t.Fatalf("sendCronMenu() error = %v", err)
		}
		if len(c.sentTexts) != 1 || c.sentTexts[0] != "Cron não está disponível." {
			t.Fatalf("cron menu denial = %v", c.sentTexts)
		}
	})

	t.Run("model provider ordering", func(t *testing.T) {
		t.Parallel()
		providers := []string{"zzz-provider", "ollama", "openai", "lm-studio"}
		sortModelProviderOrder(providers, "openai")
		want := []string{"openai", "lm-studio", "ollama", "zzz-provider"}
		if len(providers) != len(want) {
			t.Fatalf("provider order = %v, want %v", providers, want)
		}
		for i := range want {
			if providers[i] != want[i] {
				t.Fatalf("provider order = %v, want %v", providers, want)
			}
		}
	})

	t.Run("mode query default general", func(t *testing.T) {
		t.Parallel()
		store := newTestUserStore(t)
		if err := store.Save(&users.Profile{UserID: 1001, Name: "Igor", Language: "pt"}); err != nil {
			t.Fatal(err)
		}
		bc := &BotController{userStore: store}
		c := newTestTelegramContext(42, 0, 1001, "")

		reply, err := bc.cmdSetMode(c, "/mode")
		if err != nil {
			t.Fatalf("cmdSetMode() error = %v", err)
		}
		want := "Perfil ativo: **general**.\n\nUse @perfil para aplicar outro perfil só na próxima mensagem."
		if reply != want {
			t.Fatalf("mode query reply = %q, want %q", reply, want)
		}
	})

	t.Run("mode unknown profile denial", func(t *testing.T) {
		t.Parallel()
		store := newTestUserStore(t)
		if err := store.Save(&users.Profile{UserID: 1001, Name: "Igor", Language: "pt"}); err != nil {
			t.Fatal(err)
		}
		bc := &BotController{userStore: store}
		c := newTestTelegramContext(42, 0, 1001, "")

		reply, err := bc.cmdSetMode(c, "/mode nonexistentxyz")
		if err != nil {
			t.Fatalf("cmdSetMode() error = %v", err)
		}
		want := "Perfil \"nonexistentxyz\" não encontrado ou indisponível para este usuário. Use /agents para ver os perfis disponíveis."
		if reply != want {
			t.Fatalf("mode denial = %q, want %q", reply, want)
		}
	})

	t.Run("debug last summary exact body", func(t *testing.T) {
		t.Parallel()
		summary := formatTelegramRunSummary(&runlog.RunRecord{
			RunID:        "01HXTEST123456",
			ChatID:       42,
			UserID:       777,
			Status:       runlog.RunFailed,
			Provider:     "anthropic",
			Model:        "claude-x",
			CWD:          "/repo",
			DurationMs:   2000,
			InputTokens:  10,
			OutputTokens: 20,
			CostUSD:      0.0021,
			UsedFallback: true,
			Error:        "network timeout",
			EntryPoint:   "telegram",
		})
		want := "🔎 Última execução\n" +
			"run: 01HXTEST · status: failed · 2s\n" +
			"user: 777 · chat: 42\n" +
			"model: anthropic/claude-x\n" +
			"cwd: /repo\n" +
			"cost: $0.0021 · tokens: 10 in / 20 out ⚠️ fallback\n" +
			"error: network timeout\n" +
			"entrypoint: telegram\n"
		if summary != want {
			t.Fatalf("run summary = %q, want %q", summary, want)
		}
	})

	t.Run("debug run detail header and timeline", func(t *testing.T) {
		t.Parallel()
		longMsg := strings.Repeat("x", 150)
		events := []runlog.RunEvent{
			{Timestamp: 1760000000, Level: "error", Phase: "tool", Message: longMsg},
			{Timestamp: 1760000001, Level: "warn", Phase: "reply"},
			{Timestamp: 1760000002, Level: "info", Phase: "done", Message: "ok"},
		}
		detail := formatTelegramRunDetail(&runlog.RunRecord{
			RunID:        "01HXTEST123456",
			Status:       runlog.RunCompleted,
			EntryPoint:   "telegram",
			AgentName:    "developer",
			Provider:     "anthropic",
			Model:        "claude-x",
			DurationMs:   1500,
			InputTokens:  100,
			OutputTokens: 50,
			CostUSD:      0.002,
		}, events)

		wantHeader := "📋 Execução 01HXTEST123456\n\n" +
			"Status: completed\n" +
			"Entrypoint: telegram\n" +
			"Agent: developer\n" +
			"Provider: anthropic\n" +
			"Model: claude-x\n" +
			"Duração: 1.5s\n" +
			"Tokens: 100 in / 50 out\n" +
			"Custo: $0.0020\n"
		header, found := strings.CutPrefix(detail, wantHeader)
		if !found {
			t.Fatalf("detail header = %q, want prefix %q", detail, wantHeader)
		}
		timelineIdx := strings.Index(header, "\nTimeline:\n")
		if timelineIdx < 0 {
			t.Fatalf("detail missing timeline: %q", detail)
		}
		timeline := header[timelineIdx+len("\nTimeline:\n"):]
		lines := strings.Split(strings.TrimSuffix(timeline, "\n"), "\n")
		if len(lines) != 3 {
			t.Fatalf("timeline lines = %d, want 3: %q", len(lines), timeline)
		}
		t0 := time.Unix(1760000000, 0).Format("15:04:05")
		t1 := time.Unix(1760000001, 0).Format("15:04:05")
		t2 := time.Unix(1760000002, 0).Format("15:04:05")
		if !strings.HasPrefix(lines[0], t0+" ❌ tool ") {
			t.Fatalf("timeline line 1 = %q, want %q prefix", lines[0], t0+" ❌ tool ")
		}
		if !strings.HasSuffix(lines[0], "...") || strings.Contains(lines[0], longMsg) {
			t.Fatalf("timeline line 1 must truncate the 150-char message rune-safe: %q", lines[0])
		}
		if lines[1] != t1+" ⚠️ reply" {
			t.Fatalf("timeline line 2 = %q, want %q", lines[1], t1+" ⚠️ reply")
		}
		if !strings.HasSuffix(lines[2], "done ok") || !strings.HasPrefix(lines[2], t2) {
			t.Fatalf("timeline line 3 = %q, want %q shape", lines[2], t2+" <marker> done ok")
		}
	})

	t.Run("usage nil stats degrades", func(t *testing.T) {
		t.Parallel()
		got := formatSessionUsage(nil)
		want := "📊 Não consegui ler o uso da sessão agora. Tente novamente em instantes."
		if got != want {
			t.Fatalf("usage nil stats = %q, want %q", got, want)
		}
	})
}

// TestCommandDispatchContractDispatchGuards pins the dispatch-level owner
// guards and the unknown-command contract created by the handleCommand
// decomposition: dispatchCommand is the observable surface of handleCommand
// (which only adds logging and sending on top). A non-owner must receive the
// exact denial with no handler side effects, and an unrecognized type must
// surface as ok=false so handleCommand keeps the original unknown-command
// error (no log, no send). Usage has no CommandType at all — bot_middleware
// calls cmdUsage directly, outside MatchCommand dispatch.
func TestCommandDispatchContractDispatchGuards(t *testing.T) {
	t.Parallel()

	c := newTestTelegramContext(42, 0, 999, "")
	newNonOwner := func(lister *fakeModelLister) *BotController {
		sessions := session.NewStore()
		sessions.SetSession(42, 0, 999, "/tmp/keep.jsonl")
		return &BotController{
			config:      &config.AppConfig{DefaultOwnerUserID: 42, Providers: map[string]config.ProviderConfig{}},
			modelLister: lister,
			sessions:    sessions,
		}
	}

	t.Run("set model denied at dispatch level", func(t *testing.T) {
		t.Parallel()
		lister := &fakeModelLister{models: [][]bridge.ModelInfo{{{Provider: "openai", ID: "gpt-5"}}}}
		bc := newNonOwner(lister)

		reply, ok, err := bc.dispatchCommand(c, &MatchedCommand{Type: CmdSetModel, Text: "/model gpt-5"}, 42, 0, 999)
		if !ok || err != nil {
			t.Fatalf("dispatchCommand() = (%q, %v, %v)", reply, ok, err)
		}
		if reply != "Permissão negada. Apenas o owner pode trocar o modelo." {
			t.Fatalf("denial = %q", reply)
		}
		if lister.calls != 0 {
			t.Fatalf("dispatched cmdSetModel consulted the catalog %d times", lister.calls)
		}
		if got := bc.sessions.GetSession(42, 0, 999); got != "/tmp/keep.jsonl" {
			t.Fatalf("denied dispatch mutated the session store: %q", got)
		}
	})

	t.Run("refresh models denied at dispatch level", func(t *testing.T) {
		t.Parallel()
		lister := &fakeModelLister{models: [][]bridge.ModelInfo{{{Provider: "openai", ID: "gpt-5"}}}}
		bc := newNonOwner(lister)

		reply, ok, err := bc.dispatchCommand(c, &MatchedCommand{Type: CmdRefreshModels, Text: "atualiza modelos"}, 42, 0, 999)
		if !ok || err != nil {
			t.Fatalf("dispatchCommand() = (%q, %v, %v)", reply, ok, err)
		}
		if reply != "Permissão negada. Apenas o owner pode atualizar a lista de modelos." {
			t.Fatalf("denial = %q", reply)
		}
		if lister.calls != 0 {
			t.Fatalf("dispatched cmdRefreshModels consulted the catalog %d times", lister.calls)
		}
	})

	debugDenials := []struct {
		name string
		typ  CommandType
		text string
	}{
		{name: "debug last", typ: CmdDebugLast, text: "/debug last"},
		{name: "debug run", typ: CmdDebugRun, text: "/debug run 01HXABCD1234"},
		{name: "debug errors", typ: CmdDebugErrors, text: "/debug errors"},
	}
	for _, d := range debugDenials {
		t.Run(d.name+" denied at dispatch level", func(t *testing.T) {
			t.Parallel()
			bc := newNonOwner(&fakeModelLister{})

			reply, ok, err := bc.dispatchCommand(c, &MatchedCommand{Type: d.typ, Text: d.text}, 42, 0, 999)
			if !ok || err != nil {
				t.Fatalf("dispatchCommand() = (%q, %v, %v)", reply, ok, err)
			}
			if reply != "Permissão negada. Comando apenas para o owner." {
				t.Fatalf("denial = %q", reply)
			}
		})
	}

	t.Run("unknown type surfaces ok=false", func(t *testing.T) {
		t.Parallel()
		bc := newNonOwner(&fakeModelLister{})

		_, ok, err := bc.dispatchCommand(c, &MatchedCommand{Type: CommandType(9999), Text: "x"}, 42, 0, 999)
		if ok || err != nil {
			t.Fatalf("unknown type must surface ok=false: ok=%v err=%v", ok, err)
		}
	})
}
