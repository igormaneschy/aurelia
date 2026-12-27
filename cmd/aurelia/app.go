package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/deps"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/localrun"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/persona"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/internal/security"
	"github.com/igormaneschy/aurelia/internal/session"
	"github.com/igormaneschy/aurelia/internal/telegram"
	"github.com/igormaneschy/aurelia/internal/tuisessions"
	"github.com/igormaneschy/aurelia/internal/users"
	"github.com/igormaneschy/aurelia/pkg/stt"
)

type app struct {
	config           *config.AppConfig
	resolver         *runtime.PathResolver
	exePath          string
	bridge           *bridge.Bridge
	agents           *agents.Registry
	cronStore        *cron.SQLiteCronStore
	bindings         projectbinding.Store
	runLog           runlog.Store
	memoryProvider   memorycontext.Provider
	bot              *telegram.BotController
	sessions         *session.Store
	scheduler        *cron.Scheduler
	schedulerStarted bool
	cronCtx          context.Context
	cronCancel       context.CancelFunc
	cardDone         chan struct{}
	ipcServer        *ipc.Server
	uploads          *ipc.UploadManager
	localRuns        *localrun.Manager
	tuiSessions      tuisessions.Store

	onboardingStore *users.OnboardingStore
}

var runClaudeAuthStatus = func() ([]byte, error) {
	claudePath, err := exec.LookPath("claude")
	if err != nil {
		if home, homeErr := os.UserHomeDir(); homeErr == nil {
			fallback := filepath.Join(home, ".local", "bin", "claude")
			if stat, statErr := os.Stat(fallback); statErr == nil && !stat.IsDir() {
				claudePath = fallback
			}
		}
	}
	if claudePath == "" {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, claudePath, "auth", "status").Output()
}

func bootstrapApp() (*app, error) {
	resolver, err := runtime.New()
	if err != nil {
		return nil, fmt.Errorf("resolve instance root: %w", err)
	}
	if err := runtime.Bootstrap(resolver); err != nil {
		return nil, fmt.Errorf("bootstrap instance directory: %w", err)
	}

	cfg, err := config.Load(resolver)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	observability.InitLogger(observability.LoggerConfig{Level: cfg.LogLevel, Format: cfg.LogFormat})
	setProviderEnv(cfg)

	baseProvider := memorycontext.NewAIMemoryProvider(memorycontext.AIMemoryOptions{})
	memProvider := memorycontext.NewCachedProvider(baseProvider, memorycontext.NewCache(memorycontext.DefaultCacheTTL))
	log.Printf("memory provider: ai-memory (MCP read-only working set)")

	// Check runtime dependencies before touching the bridge.
	checkResult := deps.CheckAll()
	for _, d := range checkResult.Deps {
		if d.Required && !d.Found {
			return nil, fmt.Errorf("%s is required but not found. Install: %s", d.Name, d.InstallURL)
		}
		if d.Required && d.Found && !d.VersionOK {
			return nil, fmt.Errorf("%s v%s found but >= %s required. Update: %s", d.Name, d.Version, d.MinVersion, d.InstallURL)
		}
		if !d.Required && !d.Found {
			log.Printf("Warning: %s not found — some features may be limited", d.Name)
		}
	}

	// Isolate PI agent directory to prevent credential conflicts with PI CLI.
	// The bridge will use ~/.aurelia/pi-agent/ instead of ~/.pi/agent/.
	homeDir, _ := os.UserHomeDir()
	if homeDir == "" {
		log.Printf("Warning: cannot determine home directory — PI_CODING_AGENT_DIR not set, bridge will use default ~/.pi/agent/")
	} else {
		if err := os.Setenv("PI_CODING_AGENT_DIR", filepath.Join(homeDir, ".aurelia", "pi-agent")); err != nil {
			return nil, fmt.Errorf("set PI_CODING_AGENT_DIR: %w", err)
		}
	}

	br := setupBridge()
	applyBridgeSecurity(br, cfg.SecurityConfig)
	// Restrict bridge env to essential vars + known provider API keys.
	// AURELIA_HOME lets the agent's cron CLI resolve the same instance root as the daemon.
	br.SetEnvAllowlist(bridge.AllowlistEnv(append(knownProviderEnvVars(cfg), "AURELIA_HOME")...))
	personaSvc := setupPersona(resolver)

	agentReg, err := agents.Load(resolver.Agents())
	if err != nil {
		log.Printf("Warning: failed to load agents registry: %v (continuing without agents)", err)
		agentReg = nil
	}

	cronStore, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		return nil, fmt.Errorf("initialize cron store: %w", err)
	}
	bindings, err := projectbinding.NewSQLiteStore(resolver.DBPath("project_bindings.db"))
	if err != nil {
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize project binding store: %w", err)
	}

	runLogStore, err := runlog.NewSQLiteStore(resolver.DBPath("runlog.db"))
	if err != nil {
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize runlog store: %w", err)
	}

	onboardingStore, err := users.NewOnboardingStoreFromFile(resolver.DBPath("onboarding.db"))
	if err != nil {
		if closeErr := runLogStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close runlog store: %v", closeErr)
		}
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize onboarding store: %w", err)
	}

	tuiSessionsStore, err := tuisessions.NewSQLiteStore(resolver.DBPath("tui_sessions.db"))
	if err != nil {
		if closeErr := onboardingStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close onboarding store: %v", closeErr)
		}
		if closeErr := runLogStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close runlog store: %v", closeErr)
		}
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize tui sessions store: %w", err)
	}

	// Defer cleanup so every subsequent error path closes tuiSessionsStore.
	var tuiSessionsOK bool
	defer func() {
		if !tuiSessionsOK {
			_ = tuiSessionsStore.Close()
		}
	}()

	transcriber, err := buildTranscriber(cfg)
	if err != nil {
		if closeErr := onboardingStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close onboarding store: %v", closeErr)
		}
		if closeErr := runLogStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close runlog store: %v", closeErr)
		}
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize transcriber: %w", err)
	}

	cronSvc := cron.NewService(cronStore, nil)
	cronHandler := telegram.NewCronCommandHandler(cronSvc)
	exePath, err := os.Executable()
	if err != nil {
		log.Printf("Warning: failed to resolve executable path: %v", err)
	}
	sessions, err := session.NewPersistentStore(resolver.DBPath("sessions.json"))
	if err != nil {
		log.Printf("Warning: failed to load session snapshot, starting with empty sessions: %v", err)
		sessions = session.NewStore()
	}

	br.SetOnDeath(func() {
		log.Printf("bridge: process died, deactivating all sessions")
		sessions.DeactivateAll()
	})

	telegramEnabled := envFlag("AURELIA_ENABLE_TELEGRAM", true)
	bot, err := telegram.NewBotController(
		cfg, br, agentReg, personaSvc, transcriber,
		cronHandler, resolver.MemoryPersonas(), exePath, sessions, resolver, bindings,
		!telegramEnabled,
	)
	if err != nil {
		if closeErr := onboardingStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close onboarding store: %v", closeErr)
		}
		if closeErr := runLogStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close runlog store: %v", closeErr)
		}
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize telegram bot: %w", err)
	}
	bot.SetRunLog(runLogStore)
	bot.SetMemoryProvider(memProvider)
	bot.SetOnboardingStore(onboardingStore)

	// When the user changes the default model via /model, the live cfg has been
	// mutated already; re-export the provider env vars so the bridge picks up
	// the right API key on its next query.
	bot.SetProviderEnvRefresher(func() { setProviderEnv(cfg) })

	// Wire project index for fast project lookup.
	if homeDir == "" {
		return nil, fmt.Errorf("cannot determine home directory for project index path")
	}
	jsonPath := runtime.PersistPath(filepath.Join(homeDir, ".aurelia"))
	projectIndex := runtime.NewProjectIndex(nil, jsonPath)
	bot.SetProjectIndex(projectIndex)
	goSafe("project index rebuild", func() {
		rebuildCtx, rebuildCancel := context.WithCancel(context.Background())
		defer rebuildCancel()
		// Initial rebuild in background.
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		if err := projectIndex.Rebuild(rebuildCtx); err != nil {
			log.Printf("project index: initial rebuild error: %v", err)
		}
		for {
			select {
			case <-ticker.C:
				if err := projectIndex.Rebuild(rebuildCtx); err != nil {
					log.Printf("project index: rebuild error: %v", err)
				}
			case <-rebuildCtx.Done():
				return
			}
		}
	})

	scheduler, err := setupCronScheduler(cronStore, br, agentReg, personaSvc, bot, cfg.DefaultProvider, cfg.DefaultModel, exePath, users.NewResolver(resolver.Root()), cfg.DefaultOwnerUserIDOrFallback(), &cfg.SecurityConfig)
	if err != nil {
		if closeErr := onboardingStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close onboarding store: %v", closeErr)
		}
		if closeErr := runLogStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close runlog store: %v", closeErr)
		}
		if closeErr := bindings.Close(); closeErr != nil {
			log.Printf("Warning: failed to close project binding store: %v", closeErr)
		}
		if closeErr := cronStore.Close(); closeErr != nil {
			log.Printf("Warning: failed to close cron store: %v", closeErr)
		}
		return nil, fmt.Errorf("initialize cron scheduler: %w", err)
	}

	cronCtx, cronCancel := context.WithCancel(context.Background())

	// Create IPC server for TUI communication.
	var ipcServer *ipc.Server
	socketPath, sockErr := ipc.DefaultSocketPath()
	if sockErr == nil {
		ipcServer, sockErr = ipc.NewServer(socketPath)
	}
	if sockErr != nil {
		log.Printf("Warning: failed to create IPC server: %v (TUI will not be available)", sockErr)
	} else {
		slog.Info("ipc: listening", "socket", socketPath)
	}

	localRuns := localrun.NewManager(localrun.Options{RunLog: runLogStore})
	var uploads *ipc.UploadManager
	if ipcServer != nil {
		uploads = ipcServer.Uploads
	}

	tuiSessionsOK = true
	return &app{
		config:          cfg,
		resolver:        resolver,
		exePath:         exePath,
		bridge:          br,
		agents:          agentReg,
		cronStore:       cronStore,
		bindings:        bindings,
		runLog:          runLogStore,
		memoryProvider:  memProvider,
		bot:             bot,
		sessions:        sessions,
		scheduler:       scheduler,
		cronCtx:         cronCtx,
		cronCancel:      cronCancel,
		ipcServer:       ipcServer,
		uploads:         uploads,
		localRuns:       localRuns,
		tuiSessions:     tuiSessionsStore,
		onboardingStore: onboardingStore,
	}, nil
}

// setupBridge creates the Bridge, ensuring ~/.aurelia/bridge/ is bootstrapped.
// applyBridgeSecurity sets the policy stage on the bridge that chat, cron and the TUI
// share. It runs where the bridge is created, so no early return in cron wiring can
// leave the stage unset.
func applyBridgeSecurity(br *bridge.Bridge, sec security.SecurityConfig) {
	br.SetSoftRulesEnforced(sec.SoftRulesEnforced)
}

func setupBridge() *bridge.Bridge {
	home, _ := os.UserHomeDir()
	aureliBridgeDir := filepath.Join(home, ".aurelia", "bridge")
	if _, setupErr := bridge.EnsureBridge(aureliBridgeDir, bridge.EmbeddedBundleJS); setupErr != nil {
		log.Printf("Warning: bridge auto-setup failed: %v", setupErr)
	}
	bridgeDir := findBridgeDir()
	if bridgeDir == "" {
		bridgeDir = aureliBridgeDir
	}
	bundlePath := filepath.Join(bridgeDir, "bundle.js")

	// minBundleSize guards against a truncated bundle.js (e.g. an aborted
	// esbuild run leaving an empty file). The real bundle is ~12 MB; below
	// this threshold we assume corruption and fall back to running tsx.
	const minBundleSize = 10 * 1024
	switch info, err := os.Stat(bundlePath); {
	case err != nil:
		// Missing bundle — let the bridge fall back to tsx.
		bundlePath = ""
	case info.Size() < minBundleSize:
		log.Printf("warning: bridge bundle.js exists but is only %d bytes (<%d); using tsx fallback", info.Size(), minBundleSize)
		bundlePath = ""
	}

	return bridge.New(bridgeDir, bundlePath)
}

// setupPersona builds the canonical identity service from persona and playbook files.
func setupPersona(resolver *runtime.PathResolver) *persona.CanonicalIdentityService {
	personasDir := resolver.MemoryPersonas()
	memoryDir := resolver.Memory()
	ownerPlaybookPath := filepath.Join(memoryDir, "OWNER_PLAYBOOK.md")
	lessonsLearnedPath := filepath.Join(memoryDir, "LESSONS_LEARNED.md")

	cwd, err := os.Getwd()
	if err != nil {
		log.Printf("Warning: failed to resolve working directory for project playbook: %v", err)
		cwd = ""
	}
	if err := runtime.BootstrapProject(cwd); err != nil {
		log.Printf("Warning: failed to bootstrap project-local Aurelia directory: %v", err)
	}
	var projectPlaybookPath string
	if cwd != "" {
		projectPlaybookPath = filepath.Join(cwd, "docs", "PROJECT_PLAYBOOK.md")
	}

	return persona.NewCanonicalIdentityService(
		filepath.Join(personasDir, "IDENTITY.md"),
		filepath.Join(personasDir, "SOUL.md"),
		filepath.Join(personasDir, "USER.md"),
		ownerPlaybookPath,
		lessonsLearnedPath,
		projectPlaybookPath,
	)
}

func setupCronScheduler(
	cronStore *cron.SQLiteCronStore,
	br *bridge.Bridge,
	agentReg *agents.Registry,
	personaSvc *persona.CanonicalIdentityService,
	bot *telegram.BotController,
	defaultProvider string,
	defaultModel string,
	exePath string,
	userResolver *users.Resolver,
	defaultOwnerUserID int64,
	secCfg *security.SecurityConfig,
) (*cron.Scheduler, error) {
	if agentReg == nil {
		return nil, nil
	}

	cronRuntime := cron.NewBridgeCronRuntime(
		br,
		agentReg,
		personaSvc,
		defaultProvider,
		defaultModel,
	)
	cronRuntime.SetExePath(exePath)
	if agentDir := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); agentDir != "" {
		cronRuntime.SetMCPConfigPath(filepath.Join(agentDir, "mcp.json"))
	}
	cronRuntime.SetSecurityConfig(secCfg)
	cronRuntime.SetApprovalStore(cronStore)
	bot.SetCronApprovalReviews(cron.NewApprovalReviews(cronStore, cronRuntime, nil))
	if userResolver != nil {
		cronRuntime.SetUserResolver(userResolver)
	}

	delivery := cron.NewTelegramDelivery(bot.ChatSender())
	cronRuntime.SetDelivery(func(ctx context.Context, job cron.CronJob, result *cron.ExecutionResult, execErr error) error {
		return delivery.Deliver(ctx, job, result, execErr)
	})

	scheduler, err := cron.NewScheduler(cronStore, cronRuntime, nil, cron.SchedulerConfig{
		PollInterval: 15 * time.Second,
	})
	if err != nil {
		return nil, err
	}

	registerScheduledAgents(cronStore, agentReg, defaultOwnerUserID)
	return scheduler, nil
}

// envFlag reads a boolean environment flag. An unset or empty value uses
// defaultValue; an invalid value turns the surface off so a typo cannot
// silently start a production consumer.
func envFlag(name string, defaultValue bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return defaultValue
	}
	switch strings.ToLower(raw) {
	case "on", "yes":
		return true
	case "off", "no":
		return false
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		log.Printf("invalid %s=%q; treating as false", name, raw)
		return false
	}
	return value
}

func (a *app) start() {
	// Reconcile cron executions from a previous process before the scheduler
	// can pick up the same due job again.
	a.reconcileCronExecutions()
	cronEnabled := envFlag("AURELIA_ENABLE_CRON", true)
	telegramEnabled := envFlag("AURELIA_ENABLE_TELEGRAM", true)

	if a.scheduler != nil {
		if cronEnabled {
			a.schedulerStarted = true
			goSafe("cron scheduler", func() {
				if err := a.scheduler.Start(a.cronCtx); err != nil && err != context.Canceled {
					log.Printf("Warning: cron scheduler stopped with error: %v", err)
				}
			})
		} else {
			log.Printf("cron scheduler disabled (AURELIA_ENABLE_CRON=0)")
		}
	}
	a.startCronCardDispatcher(cronEnabled, telegramEnabled)
	a.startSessionGC()
	if a.ipcServer != nil {
		// Wire TUI handler before starting.
		a.ipcServer.StreamHandler = makeTUIHandler(a)
		goSafe("ipc server", func() { a.ipcServer.Start() })
	}
	if telegramEnabled && a.bot != nil {
		goSafe("bot", func() { a.bot.Start() })
		// AUR-010: evaluate long-session nudge eligibility once at startup /
		// cold-restart after the session store has loaded, not only on the
		// next active turn with stats. Exactly-once is shared with per-turn.
		if pipelineSvc := a.bot.Pipeline(); pipelineSvc != nil {
			goSafe("startup nudge evaluation", func() {
				pipelineSvc.EvaluatePendingNudgesAtStartup(a.cronCtx)
			})
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("panic in interrupted session notifier: %v", r)
				}
			}()
			time.Sleep(2 * time.Second)
			maxAge := a.bot.InterruptedSessionMaxAgeFromConfig()
			a.bot.NotifyRecentInterruptedSessions(maxAge)
		}()
	} else if !telegramEnabled {
		log.Printf("telegram polling disabled (AURELIA_ENABLE_TELEGRAM=0)")
	}

	// Reconcile stale run_journal rows from before this process start
	go a.reconcileStaleRuns()
	goSafe("runlog pruner", a.runlogPruner)
}

// goSafe launches fn in a new goroutine with a top-level defer recover().
// If fn panics, the panic is logged with a stack trace instead of crashing
// the daemon.
func goSafe(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic in goroutine %q: %v\n%s", name, r, debug.Stack())
			}
		}()
		fn()
	}()
}

func (a *app) reconcileCronExecutions() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic in reconcileCronExecutions: %v", r)
		}
	}()

	if a.cronStore == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reconciled, err := a.cronStore.ReconcileStaleExecutions(ctx, time.Now().UTC())
	if err != nil {
		log.Printf("Warning: cron execution reconcile failed: %v", err)
		return
	}
	if reconciled > 0 {
		log.Printf("cron: reconciled %d interrupted execution(s) after restart", reconciled)
	}
}

func (a *app) reconcileStaleRuns() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic in reconcileStaleRuns: %v", r)
		}
	}()

	if a.runLog == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Mark stale run_journal rows as interrupted: any row still running
	// after a restart belonged to the previous process. This keeps the
	// timeline honest (A5/T5) — a run cut off by deploy/shutdown is
	// interrupted, never silently left as "running". The cutoff (boot time)
	// protects runs started after boot (e.g. cron racing the reconcile).
	if a.runLog != nil {
		marked, err := a.runLog.MarkStaleRunsInterrupted(ctx, time.Now())
		if err != nil {
			log.Printf("Warning: failed to mark stale runs interrupted: %v", err)
		} else if marked > 0 {
			log.Printf("runlog: marked %d stale run(s) as interrupted (daemon restart)", marked)
		}
	}
}

// runlogPruneInterval controls how often terminal runs outside the retention
// window are pruned while the daemon is running.
const runlogPruneInterval = 24 * time.Hour

func (a *app) runlogPruner() {
	if a.runLog == nil || a.config == nil || a.config.RunlogRetentionDays() <= 0 {
		return
	}
	a.pruneRunlog()

	ticker := time.NewTicker(runlogPruneInterval)
	defer ticker.Stop()
	for {
		select {
		case <-a.cronCtx.Done():
			return
		case <-ticker.C:
			a.pruneRunlog()
		}
	}
}

func (a *app) pruneRunlog() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("panic in pruneRunlog: %v", r)
		}
	}()

	if a.runLog == nil || a.config == nil {
		return
	}
	days := a.config.RunlogRetentionDays()
	if days <= 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	result, err := a.runLog.Prune(ctx, runlog.PruneOptions{OlderThan: cutoff})
	if err != nil {
		log.Printf("Warning: runlog prune failed: %v", err)
		return
	}
	if result.RunsDeleted > 0 || result.EventsDeleted > 0 {
		log.Printf("runlog: pruned %d runs and %d events (retention=%d days)", result.RunsDeleted, result.EventsDeleted, days)
	}
}

func (a *app) startSessionGC() {
	if a.sessions == nil || a.config == nil {
		return
	}
	ttlHours := a.config.SessionTTLHours
	if ttlHours <= 0 {
		ttlHours = 168
	}
	maxAge := time.Duration(ttlHours) * time.Hour
	goSafe("session GC", func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-a.cronCtx.Done():
				return
			case <-ticker.C:
				a.sessions.GC(maxAge)
			}
		}
	})
}

func (a *app) shutdown(ctx context.Context) {
	if a.ipcServer != nil {
		// IPC server is shut down last — TUI clients should still see
		// shutdown messages while other services drain.
		defer func() {
			if err := a.ipcServer.Close(); err != nil {
				log.Printf("Warning: IPC server close error: %v", err)
			}
		}()
	}

	if a.cronCancel != nil {
		a.cronCancel()
	}
	// Drain the scheduler before closing the bridge and cron store so an
	// in-flight job can persist its terminal interrupted/failed state.
	if a.schedulerStarted && a.scheduler != nil {
		waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := a.scheduler.Wait(waitCtx); err != nil {
			log.Printf("Warning: cron scheduler shutdown timed out: %v", err)
		}
	}
	a.waitCronCardDispatcher()
	if a.bot != nil {
		done := make(chan struct{})
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("Panic: bot stop recovered: %v", r)
				}
				close(done)
			}()
			a.bot.Stop()
		}()
		select {
		case <-done:
		case <-ctx.Done():
			log.Println("Warning: bot shutdown timed out")
		}
	}
	if a.localRuns != nil {
		a.localRuns.Close(ctx)
	}
	// AUR-007: flush any touch update coalesced inside the throttling window
	// so a graceful restart does not lose lastSeen/cwdSeen.
	if a.sessions != nil {
		a.sessions.Flush()
	}
}

func (a *app) close() {
	if a.bridge != nil {
		a.bridge.Stop()
	}
	if a.cronStore != nil {
		if err := a.cronStore.Close(); err != nil {
			log.Printf("Warning: failed to close cron store: %v", err)
		}
	}
	if a.bindings != nil {
		if err := a.bindings.Close(); err != nil {
			log.Printf("Warning: failed to close project binding store: %v", err)
		}
	}
	if a.runLog != nil {
		if err := a.runLog.Close(); err != nil {
			log.Printf("Warning: failed to close runlog store: %v", err)
		}
	}
	if a.onboardingStore != nil {
		if err := a.onboardingStore.Close(); err != nil {
			log.Printf("Warning: failed to close onboarding store: %v", err)
		}
	}
	if a.tuiSessions != nil {
		if err := a.tuiSessions.Close(); err != nil {
			log.Printf("Warning: failed to close tui sessions store: %v", err)
		}
	}
}

// deriveProviderEnvName returns the conventional API key env var name for the
// given provider. Known providers use the explicit piProviderEnvName mapping;
// custom providers derive <UPPER>_API_KEY from the normalized name.
func deriveProviderEnvName(provider string) string {
	if envName := piProviderEnvName(provider); envName != "" {
		return envName
	}
	normalized := config.NormalizeProvider(provider)
	return strings.ToUpper(strings.ReplaceAll(normalized, "-", "_")) + "_API_KEY"
}

// setProviderEnv exports provider credentials as env vars consumed by PI.
func setProviderEnv(cfg *config.AppConfig) {
	provider := config.NormalizeProvider(cfg.DefaultProvider)
	authMode := cfg.ProviderAuthMode(provider)

	// Subscription mode remains supported for Anthropic when the PI auth store is
	// already configured. We also keep the legacy Claude auth check as fallback.
	if provider == "anthropic" && authMode == "subscription" {
		_ = os.Unsetenv("ANTHROPIC_API_KEY")
		_ = os.Unsetenv("ANTHROPIC_BASE_URL")
		if hasPIAuth("anthropic") {
			return
		}
		home, _ := os.UserHomeDir()
		if !hasClaudeSubscriptionAuth(home) {
			log.Fatalf("Anthropic subscription requires PI /login or Claude auth. Run 'pi /login' or 'claude auth login' first.")
		}
		return
	}

	// Set env vars for all configured providers that have a non-empty API key.
	for p, pc := range cfg.Providers {
		if pc.APIKey == "" {
			continue
		}
		if envName := deriveProviderEnvName(p); envName != "" {
			_ = os.Setenv(envName, pc.APIKey)
		}
	}
}

func piProviderEnvName(provider string) string {
	switch config.NormalizeProvider(provider) {
	case "anthropic":
		return "ANTHROPIC_API_KEY"
	case "kimi":
		return "KIMI_API_KEY"
	case "openrouter":
		return "OPENROUTER_API_KEY"
	case "zai":
		return "ZAI_API_KEY"
	case "google":
		return "GEMINI_API_KEY"
	case "opencode-go":
		return "OPENCODE_API_KEY"
	case "ollama":
		return "OLLAMA_API_KEY"
	default:
		return ""
	}
}

// knownProviderEnvVars returns all provider API key env var names that may
// be set in the daemon environment. These are forwarded to the bridge
// process via the environment allowlist.
//
// The returned list includes the hardcoded known providers as a safety net
// plus all providers in cfg.Providers that have a non-empty API key.
// bridge.AllowlistEnv filters the actual os.Environ() so only vars that are
// actually set leak through.
func knownProviderEnvVars(cfg *config.AppConfig) []string {
	// Hardcoded safety net: providers that may be set via env but not in config.
	known := []string{"anthropic", "kimi", "openrouter", "zai", "google", "opencode-go", "ollama"}
	vars := make([]string, 0, len(known)+len(cfg.Providers))
	for _, p := range known {
		if envName := piProviderEnvName(p); envName != "" {
			vars = append(vars, envName)
		}
	}
	// Include env vars for all configured providers with a non-empty API key.
	for p, pc := range cfg.Providers {
		if pc.APIKey == "" {
			continue
		}
		if envName := deriveProviderEnvName(p); envName != "" {
			vars = append(vars, envName)
		}
	}
	return vars
}

func hasPIAuth(provider string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return hasPIAuthAt(home, provider)
}

// hasPIAuthAt is the testable core of hasPIAuth, accepting an explicit home
// directory to avoid coupling tests to os.UserHomeDir().
func hasPIAuthAt(home, provider string) bool {
	// Check the isolated path ONLY if it is the required symlink to PI CLI.
	// A regular file at this path means stale credentials from before the
	// symlink was established — reject it so we don't trust stale isolated auth.
	isolatedPath := filepath.Join(home, ".aurelia", "pi-agent", "auth.json")
	piCliPath := filepath.Join(home, ".pi", "agent", "auth.json")
	if _, linkErr := os.Readlink(isolatedPath); linkErr == nil {
		// Normalize the link target to handle relative symlinks (e.g.
		// ../../.pi/agent/auth.json). EvalSymlinks resolves to the
		// canonical absolute path, so comparison works reliably.
		if resolved, evalErr := filepath.EvalSymlinks(isolatedPath); evalErr == nil && resolved == piCliPath {
			// Valid symlink — check if it resolves to an auth file with this provider.
			if providerInAuthFile(isolatedPath, provider) {
				return true
			}
		}
	}

	// Fall back to PI CLI directory directly.
	return providerInAuthFile(piCliPath, provider)
}

func providerInAuthFile(path, provider string) bool {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return false
	}
	var auth map[string]any
	if err := json.Unmarshal(data, &auth); err != nil {
		return false
	}
	_, ok := auth[provider]
	return ok
}

func hasClaudeSubscriptionAuth(home string) bool {
	if home != "" {
		credPath := filepath.Join(home, ".claude", ".credentials.json")
		if stat, err := os.Stat(credPath); err == nil && !stat.IsDir() && stat.Size() > 0 {
			return true
		}
	}

	out, err := runClaudeAuthStatus()
	if err != nil {
		return false
	}

	var status struct {
		LoggedIn   bool   `json:"loggedIn"`
		AuthMethod string `json:"authMethod"`
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return false
	}
	return status.LoggedIn && status.AuthMethod == "claude.ai"
}

// findBridgeDir returns ~/.aurelia/bridge/ as the canonical bridge directory.
func findBridgeDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".aurelia", "bridge")
}

func buildTranscriber(cfg *config.AppConfig) (stt.Transcriber, error) {
	if cfg.STTProvider != "" && cfg.STTProvider != "groq" {
		log.Printf("Warning: STT provider %q is not supported; falling back to groq", cfg.STTProvider)
	}
	return stt.NewGroqTranscriber(cfg.ProviderAPIKey("groq")), nil
}

// registerScheduledAgents syncs agent schedules into the cron store.
// Uses a deterministic job ID derived from agent name so that restarts
// skip agents that already have a job registered (idempotent).
//
// Jobs are bound to the configured default owner so the human can review
// them with /cron review. Registration never creates approval: every
// scheduled-agent job remains pending until explicitly reviewed.
func registerScheduledAgents(store *cron.SQLiteCronStore, reg *agents.Registry, defaultOwnerUserID int64) {
	if reg == nil {
		return
	}
	scheduled := reg.Scheduled()
	if defaultOwnerUserID <= 0 {
		for _, a := range scheduled {
			log.Printf("Warning: scheduled agent %q not registered: no default owner user ID configured, so the job cannot be reviewed", a.Name)
		}
		return
	}
	owner := strconv.FormatInt(defaultOwnerUserID, 10)
	svc := cron.NewService(store, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, a := range scheduled {
		jobID := "scheduled-agent-" + a.Name
		mcpServers, err := cron.NormalizeMCPServers(agentMCPServers(a))
		if err != nil {
			log.Printf("Warning: scheduled agent %q has an invalid MCP server grant: %v", a.Name, err)
			continue
		}

		cwd, err := scheduledAgentCwd(a.Cwd)
		if err != nil {
			log.Printf("Warning: scheduled agent %q has an unusable cwd: %v", a.Name, err)
			continue
		}

		// Skip if a job with this ID already exists.
		existing, err := store.GetJob(ctx, jobID)
		if err != nil {
			log.Printf("Warning: failed to check existing job for agent %q: %v", a.Name, err)
			continue
		}
		if existing != nil {
			refreshScheduledJob(ctx, store, existing, scheduledJobSpec{owner: owner, agent: a, mcpServers: mcpServers, cwd: cwd})
			continue
		}

		_, err = svc.CreateJob(ctx, cron.CronJob{
			ID:           jobID,
			OwnerUserID:  owner,
			AgentName:    a.Name,
			Cwd:          cwd,
			ScheduleType: "cron",
			CronExpr:     a.Schedule,
			Prompt:       a.Prompt,
			MCPServers:   mcpServers,
		})
		if err != nil {
			log.Printf("Warning: failed to register scheduled agent %q: %v", a.Name, err)
		}
	}
}

// scheduledJobSpec is the agent definition a scheduled job is synced to.
type scheduledJobSpec struct {
	owner      string
	agent      *agents.Agent
	mcpServers []string
	cwd        string
}

// refreshScheduledJob re-syncs an existing scheduled agent job from its agent
// file. A changed definition invalidates a recorded approval. An unchanged cwd
// stays exactly as stored.
func refreshScheduledJob(ctx context.Context, store *cron.SQLiteCronStore, existing *cron.CronJob, s scheduledJobSpec) {
	a := s.agent
	cwdKept := scheduledCwdUnchanged(existing.Cwd, a.Cwd, s.cwd)
	changed := existing.OwnerUserID != s.owner || existing.AgentName != a.Name ||
		!cwdKept || existing.ScheduleType != "cron" ||
		existing.CronExpr != a.Schedule || existing.Prompt != a.Prompt ||
		!slices.Equal(existing.MCPServers, s.mcpServers)
	invalidatesApproval := existing.ApprovalRecorded && changed
	existing.OwnerUserID = s.owner
	existing.AgentName = a.Name
	if !cwdKept {
		existing.Cwd = s.cwd
	}
	existing.ScheduleType = "cron"
	existing.CronExpr = a.Schedule
	existing.Prompt = a.Prompt
	existing.MCPServers = s.mcpServers
	if err := store.UpdateJob(ctx, *existing); err != nil {
		log.Printf("Warning: failed to refresh scheduled agent %q metadata: %v", a.Name, err)
		return
	}
	if invalidatesApproval {
		log.Printf("Warning: scheduled agent %q definition changed; its prior approval was invalidated and review is required", a.Name)
	}
	log.Printf("Scheduled agent %q already registered (job %s), refreshed metadata; human review is required", a.Name, existing.ID)
}
func agentMCPServers(a *agents.Agent) []string {
	if a == nil || len(a.MCPServers) == 0 {
		return nil
	}
	names := make([]string, 0, len(a.MCPServers))
	for name := range a.MCPServers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
