package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/internal/transport"
	"github.com/igormaneschy/aurelia/pkg/images"
)

// tuiOutput implements pipeline.Output by writing IPC events through an emit
// function. It signals completion when a terminal output method is called.
// All emit calls are serialized with a mutex since the pipeline may invoke
// output methods from multiple goroutines.
type tuiOutput struct {
	mu       sync.Mutex
	emit     func(ipc.IPCEvent) error
	done     chan struct{}
	doneOnce sync.Once
	errored  bool // true if a terminal error was emitted
}

func newTUIOutput(emit func(ipc.IPCEvent) error) *tuiOutput {
	return &tuiOutput{
		emit: emit,
		done: make(chan struct{}),
	}
}

// markDone closes the done channel exactly once.
func (o *tuiOutput) markDone() {
	o.doneOnce.Do(func() {
		close(o.done)
	})
}

// send serializes an emit call under the mutex and returns the error.
func (o *tuiOutput) send(ev ipc.IPCEvent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.emit(ev)
}

func (o *tuiOutput) StartTyping(_ int64, _ int) func() {
	return func() {}
}

func (o *tuiOutput) NewProgress(_ int64, _ int) pipeline.ProgressReporter {
	return &tuiProgress{out: o, startTime: time.Now()}
}

func (o *tuiOutput) SendError(_ int64, _ int, text string) error {
	o.mu.Lock()
	o.errored = true
	o.mu.Unlock()
	err := o.send(ipc.IPCEvent{Type: ipc.EventTypeError, Error: text})
	o.markDone()
	return err
}

func (o *tuiOutput) SendReply(_ int64, _ int, text string) (int64, error) {
	err := o.send(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: text})
	o.markDone()
	return 0, err
}

func (o *tuiOutput) SendText(_ int64, _ int, text string) (transport.MessageHandle, error) {
	err := o.send(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: text})
	return nil, err
}

func (o *tuiOutput) DeleteMessage(_ transport.MessageHandle) {}

// ConfirmMessage marks done for local-handled paths (project preflight, etc.)
// that call SendText then ConfirmMessage without SendReply/SendError.
func (o *tuiOutput) ConfirmMessage(_ int64, _ int) {
	o.markDone()
}

// tuiProgress streams assistant progress to the TUI. Real assistant text
// goes through stream_chunk events; tool/state changes go through dedicated
// EventTypeProgress events so technical markers never pollute the transcript.
type tuiProgress struct {
	out       *tuiOutput
	lastText  string
	startTime time.Time
}

func (p *tuiProgress) ReportText(text string) {
	if text == "" || text == p.lastText {
		return
	}
	if len(text) > len(p.lastText) && text[:len(p.lastText)] == p.lastText {
		delta := text[len(p.lastText):]
		_ = p.out.send(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: delta})
	} else {
		_ = p.out.send(ipc.IPCEvent{
			Type: ipc.EventTypeStreamChunk,
			Body: "\n" + text + "\n",
		})
	}
	p.lastText = text
}

// emitProgress marshals and sends an EventTypeProgress event.
func (p *tuiProgress) emitProgress(payload ipc.ProgressPayload) {
	payload.ElapsedMs = time.Since(p.startTime).Milliseconds()
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("tui: progress marshal error: %v", err)
		return
	}
	_ = p.out.send(ipc.IPCEvent{Type: ipc.EventTypeProgress, Body: string(body)})
}

func (p *tuiProgress) ReportTool(toolName, detail string) {
	p.emitProgress(ipc.ProgressPayload{State: string(pipeline.ProgressStateWorking), ToolName: toolName, Detail: detail})
}

func (p *tuiProgress) ReportToolResult(_ string) {
	p.emitProgress(ipc.ProgressPayload{State: string(pipeline.ProgressStateWorking), ToolDone: true})
}

func (p *tuiProgress) ReportState(state pipeline.ProgressState, detail string) {
	p.emitProgress(ipc.ProgressPayload{State: string(state), Detail: detail})
}

func (p *tuiProgress) Delete() {}

// tuiRunGuard limits TUI pipeline runs to one at a time.
// Initialized in bootstrapApp and passed to makeTUIHandler.
type tuiRunGuard struct {
	mu           sync.Mutex
	active       bool
	cancelActive func()
}

// tryAcquire returns true if the run slot was acquired.
func (g *tuiRunGuard) tryAcquire() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active {
		return false
	}
	g.active = true
	return true
}

// release frees the run slot.
func (g *tuiRunGuard) release() {
	g.mu.Lock()
	g.active = false
	g.cancelActive = nil
	g.mu.Unlock()
}

func (g *tuiRunGuard) setCancel(fn func()) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.cancelActive = fn
	g.mu.Unlock()
}

func (g *tuiRunGuard) clearCancel() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.cancelActive = nil
	g.mu.Unlock()
}

// cancelIfActive aborts the in-flight TUI pipeline run, if any.
func (g *tuiRunGuard) cancelIfActive() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	fn := g.cancelActive
	g.mu.Unlock()
	if fn == nil {
		return false
	}
	fn()
	return true
}

// makeTUIHandler creates the IPC stream handler for TUI clients.
// All TUI requests are forced into the local TUI namespace:
// ChatID must be in [ReservedTUIChatIDFloor, ReservedTUIChatID]; any other
// value (including Telegram IDs) is forced to the default DM.
// ThreadID is always 0; UserID resolves to the canonical persona ID when
// configured (so TUI and Telegram share memory/dream/nudge), falling back
// to os.Getuid() when no persona is configured.
func makeTUIHandler(a *app) func(context.Context, ipc.IPCMessage, func(ipc.IPCEvent) error) error {
	personaID := a.config.PersonaUserID()
	return func(ctx context.Context, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
		// Emit ack for all messages.
		if err := emit(ipc.IPCEvent{Type: ipc.EventTypeAck, RequestID: msg.RequestID}); err != nil {
			return err
		}

		switch msg.Type {
		case ipc.MsgTypeCommand:
			forceTUIIDs(&msg, personaID)
			return handleTUICommand(ctx, a, msg, emit)
		case ipc.MsgTypeHistory:
			forceTUIIDs(&msg, personaID)
			return handleTUIHistory(ctx, a, msg, emit)
		case ipc.MsgTypeSend:
			forceTUIIDs(&msg, personaID)
			return handleTUISend(ctx, a, msg, emit)
		case ipc.MsgTypeSessions:
			return handleTUISessions(ctx, a, msg, emit)
		case ipc.MsgTypeSessionCreate:
			return handleTUISessionCreate(ctx, a, msg, emit)
		case ipc.MsgTypeSessionOpen:
			return handleTUISessionOpen(ctx, a, msg, emit)
		case ipc.MsgTypeSessionDelete:
			return handleTUISessionDelete(ctx, a, msg, emit)
		case ipc.MsgTypeSessionRename:
			return handleTUISessionRename(ctx, a, msg, emit)
		case ipc.MsgTypeProjectState:
			forceTUIIDs(&msg, personaID)
			return handleTUIProjectState(ctx, a, msg, emit)
		case ipc.MsgTypeModels:
			forceTUIIDs(&msg, personaID)
			return handleTUIModels(ctx, a, msg, emit)
		case ipc.MsgTypeSubscribe:
			// Terminal error: subscribe not supported.
			return emitSessionError(emit, msg.RequestID, "subscribe not supported")
		default:
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("unknown message type: %s", msg.Type))
		}
	}
}

// forceTUIIDs clamps client-supplied IDs into the local TUI namespace.
// A ChatID already in the reserved range is preserved (the client is
// selecting a named session); anything else is forced to the default DM.
// ThreadID is always 0; UserID maps to the canonical persona ID when
// configured (so TUI and Telegram share memory/dream/nudge), falling
// back to os.Getuid() when no persona is configured.
// tuiPersonaUserID returns the canonical persona ID used by desktop sessions.
func tuiPersonaUserID(a *app) int64 {
	if a != nil && a.config != nil {
		if id := a.config.PersonaUserID(); id != 0 {
			return id
		}
	}
	return int64(os.Getuid())
}

func forceTUIIDs(msg *ipc.IPCMessage, personaUserID int64) {
	if !ipc.IsReservedTUIID(msg.ChatID) {
		msg.ChatID = ipc.ReservedTUIChatID
	}
	msg.ThreadID = 0
	if personaUserID != 0 {
		msg.UserID = personaUserID
	} else {
		msg.UserID = int64(os.Getuid())
	}
}

// handleTUICommand processes a TUI command (/cwd, /status, etc.).
func handleTUICommand(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	text := strings.TrimSpace(msg.Text)
	chatID, threadID, userID := msg.ChatID, int(msg.ThreadID), msg.UserID

	// Safety: these should already be forced by makeTUIHandler, but guard here too.
	if !ipc.IsReservedTUIID(chatID) {
		chatID = ipc.ReservedTUIChatID
	}
	if threadID != 0 {
		threadID = 0
	}

	var response string

	switch {
	case text == "/help" || text == "help":
		response = buildTUIHelp()
	case text == "/model" || strings.HasPrefix(text, "/model "):
		response = handleTUIModel(ctx, a, chatID, threadID, userID, text)
	case strings.HasPrefix(text, "/cwd"):
		response = handleTUICwd(ctx, a, chatID, threadID, userID, text)
	case text == "/mode" || strings.HasPrefix(text, "/mode "):
		response = handleTUIMode(a, userID, text)
	case text == "/agents" || strings.HasPrefix(text, "/agents "):
		response = handleTUIAgents(a, userID, text)
	case text == "/reset" || text == "/new":
		response = handleTUIReset(a, chatID, threadID, userID)
	case strings.HasPrefix(text, "/status"):
		response = handleTUIStatus(ctx, a, chatID, threadID, userID)
	default:
		response = fmt.Sprintf("Unknown command: %s", text)
	}

	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: response, RequestID: msg.RequestID}); err != nil {
		return err
	}
	return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
}

func buildTUIHelp() string {
	return strings.TrimSpace(`**Aurelia TUI Help**

Type a message and press Enter to chat.

Commands:
- /help — show this help
- /status — show daemon, model, cwd, and session status
- /model — list available models
- /model <name> — switch model
- /model auto — use PI automatic model selection
- /model refresh — refresh the model list
- /cwd — show current project binding
- /cwd <path> — set the project working directory
- /cwd clear — remove the project binding
- /mode — show active prompt profile
- /mode <profile> — set default prompt profile
- /mode explain <profile> — safe profile summary
- /agents — list available prompt profiles
- /agents verbose — list with model/capability hints
- /reset, /new — clear PI session context and start fresh
- /img <path> — attach an image (png, jpg, gif, webp)
- /attach <path> — attach a document (md, docx, pdf, etc.)

Keyboard:
- Ctrl+P — toggle project state panel
- Ctrl+S or F2 — focus sidebar to navigate sessions
- In sidebar: ↑↓ navigate, enter open, n new, d delete, esc exit
- Tab or ? after / — show and cycle command suggestions
- Ctrl+O — toggle mouse capture for wheel scroll vs native text selection
- Esc — cancel the current response
- Ctrl+L — clear the screen
- Ctrl+Y — copy the current chat transcript to clipboard
- Ctrl+R — copy the last Aurelia response to clipboard
- Ctrl+X — clear pending images
- Ctrl+V — paste image from clipboard
- Ctrl+C — quit
- Alt+Enter or Ctrl+J — insert a newline

Images:
- Use /img <path> to attach images by file path
- Use Ctrl+V to paste images from clipboard (macOS/Linux)
- Drag-and-drop image files into the terminal
- Multiple images can be attached before sending

Documents:
- Use /attach <path> to attach documents by file path
- Multiple documents can be attached before sending`)
}

// shouldSurfaceProcessError reports whether a Process error still needs a
// user-visible SendError on the TUI surface. Typed outcomes the pipeline
// already surfaced itself (AUR-002 no-active-session notice) are excluded so
// the user never sees a duplicate message.
func shouldSurfaceProcessError(err error) bool {
	return !errors.Is(err, pipeline.ErrNoActiveSession)
}

// handleTUISend processes a TUI send message through the pipeline.
func handleTUISend(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	chatID, threadID, userID := msg.ChatID, int(msg.ThreadID), msg.UserID

	text := strings.TrimSpace(msg.Text)
	if text == "" && len(msg.Images) == 0 && len(msg.Attachments) == 0 {
		if err := emit(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "Empty message", RequestID: msg.RequestID}); err != nil {
			return err
		}
		return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
	}

	// Handle document attachments BEFORE the concurrency guard so that
	// I/O (stat, copy) does not block other TUI sends (fix A3).
	var attachmentNote string
	if len(msg.Attachments) > 0 {
		chatKey := projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID}
		resolved, err := a.bindings.Resolve(ctx, chatKey)
		if err != nil || resolved == nil || resolved.Binding == nil || resolved.Binding.CWD == "" {
			return emitSessionError(emit, msg.RequestID, "Set a project with /cwd first to attach documents")
		}

		copied, err := copyAttachmentsToCWD(ctx, resolved.Binding.CWD, msg.Attachments)
		if err != nil {
			log.Printf("tui: attachment copy error: %s", err)
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("Failed to copy attachment: %s", err))
		}

		attachmentNote = buildAttachmentNote(copied)
	}

	// Enrich text with attachment note if any.
	enrichedText := text
	if attachmentNote != "" {
		enrichedText = text + attachmentNote
	}

	// Concurrency guard: only one TUI pipeline run at a time.
	if a.tuiRunGuard != nil && !a.tuiRunGuard.tryAcquire() {
		return emitSessionError(emit, msg.RequestID, "TUI request already in progress")
	}
	if a.tuiRunGuard != nil {
		defer a.tuiRunGuard.release()
	}

	// Create TUI output for pipeline events.
	output := newTUIOutput(emit)

	// Build pipeline config sharing the daemon's services.
	pipeCfg := pipeline.Config{
		AppConfig:      a.config,
		Bridge:         a.bridge,
		Agents:         a.agents,
		Sessions:       a.sessions,
		Resolver:       a.resolver,
		ExePath:        a.resolver.Root(),
		BotCwd:         a.resolver.Root(),
		Output:         output,
		Bindings:       a.bindings,
		RunLog:         a.runLog,
		MemoryProvider: a.memoryProvider,
		EntryPoint:     observability.EntryPointTUI,
	}
	if a.bot != nil {
		pipeCfg.Profiles = a.bot.ProfileResolver()
		pipeCfg.Persona = a.bot.PersonaService()
		pipeCfg.UsersStore = a.bot.UserStore()
		pipeCfg.UserResolver = a.bot.UserResolver()
		pipeCfg.TokenGuard = a.bot.TokenGuard()
	}
	pipeSvc := pipeline.NewService(pipeCfg)

	// Convert images if present.
	var attachments []bridge.ImageAttachment
	if len(msg.Images) > 0 {
		var err error
		attachments, err = convertIPCImages(msg.Images, 0) // 0 = use default max
		if err != nil {
			// Log a sanitized version — no full local paths in routine logs.
			log.Printf("tui: image conversion error: %s", images.SanitizedError(err))
			// Use SanitizedError to avoid leaking full local paths in
			// user-visible error messages.
			return emitSessionError(emit, msg.RequestID, fmt.Sprintf("Failed to process image: %s", images.SanitizedError(err)))
		}
	}

	// Launch pipeline processing (async).
	pipeErr := pipeSvc.Process(chatID, threadID, 0, enrichedText, attachments, userID, true)
	if a.tuiRunGuard != nil {
		a.tuiRunGuard.setCancel(func() { pipeSvc.Cancel(chatID, threadID, userID) })
		defer a.tuiRunGuard.clearCancel()
	}
	if pipeErr != nil {
		log.Printf("tui: pipeline process error: %s", pipeline.RedactSecrets(pipeErr.Error()))
		// AUR-002: a no-active-session follow-up already produced the
		// pipeline's actionable notice; surfacing the raw error here too
		// would duplicate the message on the Desktop surface.
		if shouldSurfaceProcessError(pipeErr) {
			_ = output.SendError(chatID, threadID, pipeline.RedactSecrets(pipeErr.Error()))
		}
	}

	// Wait for pipeline completion or context cancellation (client
	// disconnected). On cancellation, abort the pipeline so it stops
	// consuming tokens and running tools.
	select {
	case <-output.done:
	case <-ctx.Done():
		pipeSvc.Cancel(chatID, threadID, userID)
		return ctx.Err()
	}

	// Skip stream_end if a terminal error was already emitted (SendError).
	output.mu.Lock()
	errored := output.errored
	output.mu.Unlock()
	if errored {
		return nil
	}

	return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
}

// handleTUICwd processes /cwd commands from the TUI.
// All writes are forced into the reserved TUI namespace regardless of
// client-supplied IDs.
func handleTUICwd(ctx context.Context, a *app, chatID int64, threadID int, userID int64, text string) string {
	args := strings.TrimSpace(strings.TrimPrefix(text, "/cwd"))

	if args == "" {
		return buildTUICwdStatus(ctx, a, chatID, threadID)
	}

	if args == "clear" {
		key := projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID}
		oldCwd := tuiConversationCwd(ctx, a, chatID, threadID)
		if err := a.bindings.Delete(ctx, key); err != nil {
			return fmt.Sprintf("❌ Error clearing cwd: %s", err)
		}
		if a.sessions != nil {
			a.sessions.ClearCwd(chatID, threadID)
		}
		newCwd := tuiConversationCwd(ctx, a, chatID, threadID)
		resetTUISessionOnProjectChange(a, chatID, threadID, userID, oldCwd, newCwd)
		return "✅ Project binding removed."
	}

	// Validate and resolve path.
	cwd, err := runtime.ResolveProjectCwd(args)
	if err != nil {
		return fmt.Sprintf("❌ Invalid path: %s", err)
	}

	oldCwd := tuiConversationCwd(ctx, a, chatID, threadID)

	// Set binding — under the active TUI session's ChatID.
	binding := projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID},
		CWD:         cwd,
		ProjectSlug: runtime.ProjectSlug(cwd),
		Source:      projectbinding.BindingManual,
		CreatedBy:   userID,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	if err := a.bindings.Set(ctx, binding); err != nil {
		return fmt.Sprintf("❌ Error setting cwd: %s", err)
	}
	if a.sessions != nil {
		a.sessions.SetCwd(chatID, threadID, cwd)
	}
	resetTUISessionOnProjectChange(a, chatID, threadID, userID, oldCwd, cwd)
	return fmt.Sprintf("✅ Project set to: `%s`", cwd)
}

// tuiConversationCwd resolves the cwd from the binding or the session store.
func tuiConversationCwd(ctx context.Context, a *app, chatID int64, threadID int) string {
	if a.bindings != nil {
		resolved, err := a.bindings.Resolve(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
		if err == nil && resolved != nil && resolved.Binding != nil {
			return resolved.Binding.CWD
		}
	}
	if a.sessions != nil {
		return a.sessions.GetCwd(chatID, threadID)
	}
	return ""
}

// resetTUISessionOnProjectChange clears the PI session when /cwd moves the
// desktop conversation to another ai-memory project. The ai-memory session row
// is fixed at session start, so reusing it across projects would attribute
// observations and handoffs to the old project.
func resetTUISessionOnProjectChange(a *app, chatID int64, threadID int, userID int64, oldCwd, newCwd string) {
	if a.memoryProvider == nil {
		return
	}
	if memorycontext.ProjectRefFor(oldCwd) == memorycontext.ProjectRefFor(newCwd) {
		return
	}
	if a.bot != nil {
		a.bot.ResetSessionForProjectChange(chatID, threadID, userID)
		return
	}
	if a.sessions != nil {
		a.sessions.ClearSessionForUser(chatID, threadID, userID)
	}
	clearTUILatestCheckpoint(a, chatID, threadID)
}

// clearTUILatestCheckpoint removes the pre-reset run checkpoint for a desktop
// conversation so the next cold-start prompt cannot re-inject old context.
func clearTUILatestCheckpoint(a *app, chatID int64, threadID int) {
	if a == nil || a.runLog == nil {
		return
	}
	clearer, ok := a.runLog.(runlog.CheckpointClearer)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := clearer.ClearLatestCheckpoint(ctx, chatID, threadID); err != nil {
		log.Printf("tui: clear latest checkpoint failed chat=%d thread=%d: %v", chatID, threadID, err)
	}
}

// cancelTUIHandoffs expires open ai-memory handoffs for the desktop// conversation so the next session does not consume a pre-reset handoff.
func cancelTUIHandoffs(a *app, chatID int64, threadID int, userID int64) {
	if a.memoryProvider == nil {
		return
	}
	canceler, ok := a.memoryProvider.(memorycontext.HandoffCanceler)
	if !ok {
		return
	}
	cwd := tuiConversationCwd(context.Background(), a, chatID, threadID)
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := canceler.CancelHandoffs(ctx, scope); err != nil {
		log.Printf("tui: cancel pending handoffs failed chat=%d thread=%d: %v", chatID, threadID, err)
	}
}

// handleTUIReset clears the PI session for the active TUI chat.
func handleTUIReset(a *app, chatID int64, threadID int, userID int64) string {
	canceled := false
	if a.tuiRunGuard != nil {
		canceled = a.tuiRunGuard.cancelIfActive()
	}
	if a.bot != nil {
		if a.bot.ResetSession(chatID, threadID, userID, true, true) {
			canceled = true
		}
	} else {
		cancelTUIHandoffs(a, chatID, threadID, userID)
		if a.sessions != nil {
			a.sessions.ClearSessionForUser(chatID, threadID, userID)
		}
		clearTUILatestCheckpoint(a, chatID, threadID)
	}
	msg := "🗑️ Session reset. Next message starts a fresh conversation."
	if canceled {
		msg = "🛑 Active response canceled.\n" + msg
	}
	return msg
}

// buildTUICwdStatus returns a formatted cwd status string.
func buildTUICwdStatus(ctx context.Context, a *app, chatID int64, threadID int) string {
	resolved, err := a.bindings.Resolve(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
	if err != nil {
		return fmt.Sprintf("Error reading cwd: %s", err)
	}

	var b strings.Builder
	b.WriteString("**Current Working Directory**\n")
	if resolved != nil && resolved.Binding != nil {
		fmt.Fprintf(&b, "📂 Path: `%s`\n", resolved.Binding.CWD)
		if resolved.Inherited {
			b.WriteString("   (inherited from group)\n")
		}
	} else {
		b.WriteString("📂 No project set.\n")
		b.WriteString("   Use `/cwd <path>` to set one.\n")
	}

	if a.sessions != nil {
		if cwd := a.sessions.GetCwd(chatID, threadID); cwd != "" {
			fmt.Fprintf(&b, "📁 Session CWD: `%s`\n", cwd)
		}
	}

	return b.String()
}

// handleTUIStatus returns a formatted status response for the TUI.
func handleTUIStatus(ctx context.Context, a *app, chatID int64, threadID int, userID int64) string {
	var b strings.Builder
	b.WriteString("**Aurelia Status**\n")

	bridgeStatus := "offline"
	if a.bridge != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := a.bridge.Ping(pingCtx); err == nil {
			bridgeStatus = "online"
		}
	}
	fmt.Fprintf(&b, "🧠 Bridge: **%s**\n", bridgeStatus)

	if a.config != nil {
		fmt.Fprintf(&b, "⚙️ Model: **%s**\n", a.config.ModelDisplayName())
	}

	fmt.Fprintf(&b, "🎭 Profile: **%s**\n", tuiActiveProfileName(a, userID))

	if a.bindings != nil {
		resolved, err := a.bindings.Resolve(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
		if err == nil && resolved != nil && resolved.Binding != nil {
			fmt.Fprintf(&b, "📂 CWD: `%s`\n", resolved.Binding.CWD)
		} else {
			b.WriteString("📂 No project set.\n")
		}
	}

	if a.sessions != nil {
		if _, active := a.sessions.GetSessionWithState(chatID, threadID, userID); active {
			b.WriteString("💬 Session: active\n")
		} else {
			b.WriteString("💬 Session: none\n")
		}
	}

	return b.String()
}

// handleTUIProjectState gathers project state data and emits a
// EventTypeProjectState event. This is used by the TUI project panel (ctrl+p).
func handleTUIProjectState(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	chatID, threadID, userID := msg.ChatID, int(msg.ThreadID), msg.UserID

	payload := ipc.ProjectStatePayload{MemoryLayers: make([]ipc.ProjectStateMemoryLayer, 0)}

	// Resolve binding (CWD + source).
	fillTUIProjectBinding(ctx, a, chatID, threadID, &payload)

	// Bridge status.
	bridgeStatus := "offline"
	if a.bridge != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := a.bridge.Ping(pingCtx)
		cancel()
		if err == nil {
			bridgeStatus = "online"
		}
	}
	payload.BridgeStatus = bridgeStatus

	// Model.
	if a.config != nil {
		payload.Model = a.config.ModelDisplayName()
	}

	// Active agent via profile resolver.
	fillTUIProjectAgent(a, userID, &payload)

	// Memory status via the ai-memory adapter.
	fillTUIProjectMemory(ctx, a, chatID, threadID, payload.CWD, &payload)

	// Latest run log entry (user-scoped: makeTUIHandler already forced msg.UserID
	// to the persona-resolved user for MsgTypeProjectState).
	fillTUIProjectRunLog(ctx, a, chatID, threadID, userID, &payload)

	// Live session context/cost (best-effort).
	fillTUIProjectUsage(ctx, a, chatID, threadID, userID, &payload)

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal project state: %w", err)
	}

	if err := emit(ipc.IPCEvent{
		Type:      ipc.EventTypeProjectState,
		Body:      string(body),
		RequestID: msg.RequestID,
	}); err != nil {
		return err
	}
	return emit(ipc.IPCEvent{
		Type:      ipc.EventTypeStreamEnd,
		Done:      true,
		RequestID: msg.RequestID,
	})
}

// fillTUIProjectBinding populates payload CWD and binding source fields.
func fillTUIProjectBinding(ctx context.Context, a *app, chatID int64, threadID int, payload *ipc.ProjectStatePayload) {
	if a.bindings == nil {
		payload.CWD = ""
		payload.BindingSource = "none"
		return
	}
	resolved, err := a.bindings.Resolve(ctx, projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID})
	if err != nil || resolved == nil || resolved.Binding == nil {
		if a.sessions != nil {
			if cwd := a.sessions.GetCwd(chatID, threadID); cwd != "" {
				payload.CWD = cwd
				payload.BindingSource = "session"
				return
			}
		}
		payload.CWD = ""
		payload.BindingSource = "none"
		return
	}
	payload.CWD = resolved.Binding.CWD
	if resolved.Inherited {
		payload.BindingSource = "inherited"
		if ipc.IsReservedTUIID(resolved.SourceKey.ChatID) {
			payload.BindingFrom = "TUI session"
		} else {
			payload.BindingFrom = fmt.Sprintf("%d:%d", resolved.SourceKey.ChatID, resolved.SourceKey.ThreadID)
		}
	} else {
		payload.BindingSource = "manual"
	}
}

// fillTUIProjectAgent populates payload ActiveAgent using the profile resolver.
func fillTUIProjectAgent(a *app, userID int64, payload *ipc.ProjectStatePayload) {
	if a.bot == nil {
		payload.ActiveAgent = "general"
		return
	}
	resolver := a.bot.ProfileResolver()
	if resolver == nil {
		payload.ActiveAgent = "general"
		return
	}
	activeMode := ""
	if store := a.bot.UserStore(); store != nil {
		if userProfile, err := store.Get(userID); err == nil && userProfile != nil {
			activeMode = userProfile.ActiveMode
		}
	}
	profile, _, err := resolver.ResolveEffectiveForUser("", activeMode, userID, true)
	if err != nil || profile == nil {
		payload.ActiveAgent = "general"
		return
	}
	payload.ActiveAgent = profile.Name
}

// fillTUIProjectMemory populates payload memory layers and checkpoint layer.
func fillTUIProjectMemory(ctx context.Context, a *app, chatID int64, threadID int, cwd string, payload *ipc.ProjectStatePayload) {
	if a.memoryProvider == nil || cwd == "" {
		return
	}
	scope, err := memorycontext.ResolveScope(cwd, 0, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return
	}
	status, err := a.memoryProvider.Status(ctx, scope)
	if err != nil {
		log.Printf("tui: project state ai-memory status error: %v", err)
		return
	}
	payload.CheckpointLayer = "ai-memory"
	payload.MemoryLayers = []ipc.ProjectStateMemoryLayer{
		{Name: "ai-memory project", Scope: "project", Exists: status.Available, FileCount: status.Pages},
		{Name: "pending handoffs", Scope: "handoff", Exists: status.PendingHandoffs > 0, FileCount: status.PendingHandoffs},
	}
	if status.Degraded {
		payload.MemoryLayers = append(payload.MemoryLayers, ipc.ProjectStateMemoryLayer{
			Name: "ai-memory degraded", Scope: "degraded", Exists: false,
		})
	}
}

// fillTUIProjectRunLog populates payload latest run from the run log store.
// The read is user-scoped with the persona-resolved user of the request so
// another user's checkpoint can never reach the Desktop panel.
func fillTUIProjectRunLog(ctx context.Context, a *app, chatID int64, threadID int, userID int64, payload *ipc.ProjectStatePayload) {
	if a.runLog == nil {
		return
	}
	rec, err := a.runLog.LatestForUser(ctx, chatID, threadID, userID)
	if err != nil {
		log.Printf("tui: project state runlog error: %v", err)
		return
	}
	if rec == nil {
		return
	}
	checkpoint := pipeline.RedactSecrets(rec.Checkpoint)
	// Truncate to 200 runes after redaction (as required by contract).
	if utf8.RuneCountInString(checkpoint) > 200 {
		var b strings.Builder
		count := 0
		for _, r := range checkpoint {
			if count >= 200 {
				break
			}
			b.WriteRune(r)
			count++
		}
		checkpoint = b.String() + "..."
	}
	payload.LatestRun = &ipc.ProjectStateRun{
		Status:     string(rec.Status),
		Checkpoint: checkpoint,
		AgentName:  rec.AgentName,
		StartedAt:  rec.StartedAt,
		DurationMs: rec.DurationMs,
	}
}

// fillTUIProjectUsage populates live session context/cost from the Bridge
// session stats. Best-effort: a missing session or a stats failure leaves the
// fields zero and the panel hides the section instead of showing misleading
// data.
func fillTUIProjectUsage(ctx context.Context, a *app, chatID int64, threadID int, userID int64, payload *ipc.ProjectStatePayload) {
	if a.bridge == nil || a.sessions == nil {
		return
	}
	sessionFile := a.sessions.GetSession(chatID, threadID, userID)
	if sessionFile == "" {
		return
	}
	statsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	stats, err := a.bridge.GetSessionStats(statsCtx, bridge.RequestOptions{
		ChatID:   chatID,
		ThreadID: threadID,
		UserID:   userID,
		Resume:   sessionFile,
	})
	if err != nil || stats == nil {
		log.Printf("tui: project state session stats error: %v", err)
		return
	}
	payload.SessionInputTokens = stats.InputTokens
	payload.SessionOutputTokens = stats.OutputTokens
	payload.SessionCostUSD = stats.Cost
	payload.SessionContextPct = stats.ContextUsagePct
	payload.SessionContextTokens = stats.ContextTokens
	payload.SessionContextWindow = stats.ContextWindow
	if a.config != nil {
		payload.CompactAfterTokens = a.config.SessionLifecycle.CompactAfterInputTokens
	}
}
