package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/commandresult"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/localrun"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/pkg/idgen"
	"github.com/igormaneschy/aurelia/pkg/images"
)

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
		case ipc.MsgTypeRunList:
			forceTUIIDs(&msg, personaID)
			return handleTUIRunList(ctx, a, msg, emit)
		case ipc.MsgTypeRunAttach:
			forceTUIIDs(&msg, personaID)
			return handleTUIRunAttach(ctx, a, msg, emit)
		case ipc.MsgTypeRunCancel:
			forceTUIIDs(&msg, personaID)
			return handleTUIRunCancel(ctx, a, msg, emit)
		case ipc.MsgTypeFileDownload:
			forceTUIIDs(&msg, personaID)
			return handleTUIFileDownload(ctx, a, msg, emit)
		case ipc.MsgTypeFileList:
			forceTUIIDs(&msg, personaID)
			return handleTUIFileList(ctx, a, msg, emit)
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

	var response, kind string
	var data any

	switch {
	case text == "/help" || text == "help":
		response, kind = buildTUIHelp(), "help"
	case text == "/model" || strings.HasPrefix(text, "/model "):
		response, kind = handleTUIModel(ctx, a, chatID, threadID, userID, text), "model"
	case strings.HasPrefix(text, "/cwd"):
		response, kind = handleTUICwd(ctx, a, chatID, threadID, userID, text), "cwd"
	case text == "/mode" || strings.HasPrefix(text, "/mode "):
		response, kind = handleTUIMode(a, userID, text), "mode"
	case text == "/agents" || strings.HasPrefix(text, "/agents "):
		response, kind = handleTUIAgents(a, userID, text), "agents"
	case text == "/usage" || strings.HasPrefix(text, "/usage "):
		var usage *commandresult.Usage
		response, usage = handleTUIUsage(ctx, a, chatID, threadID, userID)
		kind, data = "usage", usage
	case text == "/cron" || strings.HasPrefix(text, "/cron "):
		response, kind, data = handleTUICron(ctx, a, userID, text)
	case text == "/stop" || strings.HasPrefix(text, "/stop "):
		canceled := a.localRuns != nil && a.localRuns.Cancel(chatID, "")
		if canceled {
			response = "🛑 Execução cancelada."
		} else {
			response = "Nenhuma execução ativa."
		}
		kind, data = "stop", commandresult.Stop{Cancelled: canceled}
	case text == "/reset" || text == "/new":
		response, kind = handleTUIReset(a, chatID, threadID, userID), "reset"
	case strings.HasPrefix(text, "/status"):
		response, kind = handleTUIStatus(ctx, a, chatID, threadID, userID), "status"
	default:
		response, kind = fmt.Sprintf("Unknown command: %s", text), "unknown"
	}

	if hasCapability(msg.Capabilities, "structured_commands") && kind != "" {
		payload, err := json.Marshal(commandresult.New(kind, response, data))
		if err != nil {
			return emitSessionError(emit, msg.RequestID, "failed to encode command result")
		}
		if err := emit(ipc.IPCEvent{Type: ipc.EventTypeCommandResult, Body: string(payload), RequestID: msg.RequestID}); err != nil {
			return err
		}
		return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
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
- /usage — show context, tokens, and cost for the active session
- /stop — cancel the active local run
- /cron — list scheduled jobs (review/pause/resume/del)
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

// handleTUISend starts a local run and streams it to the requesting client.
// The run is owned by localrun.Manager so it survives a client disconnect when
// the client declares the background_runs capability.
func handleTUISend(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	chatID, threadID, userID := msg.ChatID, int(msg.ThreadID), msg.UserID

	text := strings.TrimSpace(msg.Text)
	if text == "" && len(msg.Images) == 0 && len(msg.Attachments) == 0 {
		if err := emit(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "Empty message", RequestID: msg.RequestID}); err != nil {
			return err
		}
		return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
	}

	// Handle attachments before reserving the run slot so I/O does not block
	// another session's send. Documents keep requiring a project binding; images
	// also materialize into uploads/ (or the session temp workspace) so the agent
	// can reference them as files in addition to seeing the image.
	var attachmentNote string
	if len(msg.Attachments) > 0 || len(msg.Images) > 0 {
		var root string
		if len(msg.Attachments) > 0 {
			chatKey := projectbinding.ConversationKey{ChatID: chatID, ThreadID: threadID}
			resolved, err := a.bindings.Resolve(ctx, chatKey)
			if err != nil || resolved == nil || resolved.Binding == nil || resolved.Binding.CWD == "" {
				return emitSessionError(emit, msg.RequestID, "Set a project with /cwd first to attach documents")
			}
			root = resolved.Binding.CWD
		} else {
			resolvedRoot, err := allowedDownloadRoot(ctx, a, chatID, threadID)
			if err != nil {
				return emitSessionError(emit, msg.RequestID, fmt.Sprintf("Failed to prepare image attachment: %s", err))
			}
			root = resolvedRoot
		}
		var copied []copiedAttachment
		if len(msg.Attachments) > 0 {
			docs, err := copyAttachmentsToCWD(ctx, root, msg.Attachments, a.uploads)
			if err != nil {
				log.Printf("tui: attachment copy error: %s", err)
				return emitSessionError(emit, msg.RequestID, fmt.Sprintf("Failed to copy attachment: %s", err))
			}
			copied = append(copied, docs...)
		}
		if len(msg.Images) > 0 {
			imagesCopied, err := materializeUploadedImages(ctx, root, msg.Images, a.uploads)
			if err != nil {
				log.Printf("tui: image materialize error: %s", images.SanitizedError(err))
				return emitSessionError(emit, msg.RequestID, fmt.Sprintf("Failed to save image attachment: %s", images.SanitizedError(err)))
			}
			copied = append(copied, imagesCopied...)
		}
		attachmentNote = buildAttachmentNote(copied)
	}

	enrichedText := text
	if attachmentNote != "" {
		enrichedText = text + attachmentNote
	}

	if a.localRuns == nil {
		return emitSessionError(emit, msg.RequestID, "local run manager unavailable")
	}

	runID := idgen.New()
	run, err := a.localRuns.Start(localrun.StartOptions{
		ChatID:    chatID,
		ThreadID:  threadID,
		UserID:    userID,
		RequestID: msg.RequestID,
		RunID:     runID,
		EmitFiles: wantsFileDelivery(enrichedText),
		Execute: func(_ context.Context, out *localrun.Output) (func(), error) {
			pipeCfg := tuiPipelineConfig(a, runID, out)
			pipeSvc := pipeline.NewService(pipeCfg)

			var attachments []bridge.ImageAttachment
			if len(msg.Images) > 0 {
				var convErr error
				attachments, convErr = convertIPCImages(msg.Images, 0, a.uploads)
				if convErr != nil {
					log.Printf("tui: image conversion error: %s", images.SanitizedError(convErr))
					out.FailWith(fmt.Errorf("failed to process image: %s", images.SanitizedError(convErr)), true)
					return nil, nil
				}
			}

			if pipeErr := pipeSvc.Process(chatID, threadID, 0, enrichedText, attachments, userID, true, ""); pipeErr != nil {
				log.Printf("tui: pipeline process error: %s", pipeline.RedactSecrets(pipeErr.Error()))
				out.FailWith(pipeErr, shouldSurfaceProcessError(pipeErr))
				return nil, nil
			}
			return func() { pipeSvc.Cancel(chatID, threadID, userID) }, nil
		},
	})
	if errors.Is(err, localrun.ErrBusy) {
		return emitSessionError(emit, msg.RequestID, "session already has an active run")
	}
	if err != nil {
		return emitSessionError(emit, msg.RequestID, err.Error())
	}

	return attachLocalRun(ctx, a, msg, run, emit)
}

// attachLocalRun streams a run to the current connection. Legacy clients that
// do not declare background_runs keep the old behavior: a disconnect cancels
// the run.
func attachLocalRun(ctx context.Context, a *app, msg ipc.IPCMessage, run *localrun.Run, emit func(ipc.IPCEvent) error) error {
	attachErr := a.localRuns.Attach(ctx, run.ChatID, run.ID, 0, emit)
	if attachErr != nil && !errors.Is(attachErr, context.Canceled) && !errors.Is(attachErr, context.DeadlineExceeded) {
		return attachErr
	}
	if attachErr != nil && !hasCapability(msg.Capabilities, "background_runs") {
		a.localRuns.Cancel(run.ChatID, run.ID)
	}
	return nil
}

// hasCapability reports whether the client declared an optional capability.
func hasCapability(capabilities []string, want string) bool {
	for _, capability := range capabilities {
		if capability == want {
			return true
		}
	}
	return false
}

// handleTUIRunList returns active and recent runs for a local session.
func handleTUIRunList(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	if a.localRuns == nil {
		return emitSessionError(emit, msg.RequestID, "local run manager unavailable")
	}
	body, err := json.Marshal(a.localRuns.List(ctx, msg.ChatID, msg.UserID, 20))
	if err != nil {
		return emitSessionError(emit, msg.RequestID, fmt.Sprintf("failed to encode run list: %v", err))
	}
	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeRunList, Body: string(body), RequestID: msg.RequestID}); err != nil {
		return err
	}
	return emit(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true, RequestID: msg.RequestID})
}

// handleTUIRunAttach streams buffered and live events for a run.
func handleTUIRunAttach(ctx context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	if a.localRuns == nil {
		return emitSessionError(emit, msg.RequestID, "local run manager unavailable")
	}
	err := a.localRuns.Attach(ctx, msg.ChatID, msg.RunID, msg.AfterSeq, emit)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil
	case errors.Is(err, localrun.ErrNotFound):
		return emitSessionError(emit, msg.RequestID, "run not found")
	default:
		return err
	}
}

// handleTUIRunCancel requests cancellation of a session's active run.
func handleTUIRunCancel(_ context.Context, a *app, msg ipc.IPCMessage, emit func(ipc.IPCEvent) error) error {
	canceled := false
	if a.localRuns != nil {
		canceled = a.localRuns.Cancel(msg.ChatID, msg.RunID)
	}
	text := "Nenhuma execução ativa."
	if canceled {
		text = "Cancelamento solicitado."
	}
	if err := emit(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: text, RequestID: msg.RequestID}); err != nil {
		return err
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
	if a.localRuns != nil {
		canceled = a.localRuns.Cancel(chatID, "")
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
	fillTUIProjectMemory(ctx, a, chatID, threadID, userID, payload.CWD, &payload)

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
func fillTUIProjectMemory(ctx context.Context, a *app, chatID int64, threadID int, userID int64, cwd string, payload *ipc.ProjectStatePayload) {
	if a.memoryProvider == nil {
		return
	}
	if cwd == "" {
		payload.Continuity = continuityPayload(memorycontext.Continuity{State: memorycontext.ContinuityNone})
		return
	}
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		payload.Continuity = continuityPayload(memorycontext.Continuity{State: memorycontext.ContinuityNone})
		return
	}
	status, err := a.memoryProvider.Status(ctx, scope)
	if err != nil {
		log.Printf("tui: project state ai-memory status error: %v", err)
		payload.Continuity = continuityPayload(memorycontext.Continuity{
			State:   memorycontext.ContinuityUnavailable,
			Project: scope.ProjectRef(),
		})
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
	sessionFile := ""
	if a.sessions != nil {
		sessionFile = a.sessions.GetSession(chatID, threadID, userID)
	}
	payload.Continuity = continuityPayload(memorycontext.ResolveContinuity(scope, sessionFile, status))
}

func continuityPayload(c memorycontext.Continuity) *ipc.ProjectStateContinuity {
	return &ipc.ProjectStateContinuity{
		State:           string(c.State),
		Project:         c.Project,
		Origin:          c.Origin,
		PendingHandoffs: c.PendingHandoffs,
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
		log.Printf("tui: project state session stats failed session=%s kind=%s cause=%q", filepath.Base(sessionFile), bridge.SessionStatsKindOf(err), pipeline.RedactSessionErrorText(err, sessionFile))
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

// tuiPipelineConfig builds the pipeline config for one TUI run. ExePath is the
// daemon executable, which the agent's cron CLI grant is built from.
func tuiPipelineConfig(a *app, runID string, out *localrun.Output) pipeline.Config {
	pipeCfg := pipeline.Config{
		AppConfig:      a.config,
		Bridge:         a.bridge,
		Agents:         a.agents,
		Sessions:       a.sessions,
		Resolver:       a.resolver,
		ExePath:        a.exePath,
		BotCwd:         a.resolver.Root(),
		Output:         out,
		Bindings:       a.bindings,
		RunLog:         a.runLog,
		MemoryProvider: a.memoryProvider,
		EntryPoint:     observability.EntryPointTUI,
		RunID:          runID,
	}
	if a.bot != nil {
		pipeCfg.Profiles = a.bot.ProfileResolver()
		pipeCfg.Persona = a.bot.PersonaService()
		pipeCfg.UsersStore = a.bot.UserStore()
		pipeCfg.UserResolver = a.bot.UserResolver()
		pipeCfg.TokenGuard = a.bot.TokenGuard()
	}
	return pipeCfg
}
