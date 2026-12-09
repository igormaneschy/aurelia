<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "svelte/store";
  import { listen, type UnlistenFn } from "@tauri-apps/api/event";
  import { getCurrentWebview } from "@tauri-apps/api/webview";
  import { confirm as confirmDialog, save } from "@tauri-apps/plugin-dialog";

  import Sidebar from "./lib/components/Sidebar.svelte";
  import ChatHeader from "./lib/components/ChatHeader.svelte";
  import Transcript from "./lib/components/Transcript.svelte";
  import Composer from "./lib/components/Composer.svelte";
  import ProjectPanel from "./lib/components/ProjectPanel.svelte";
  import ModelPanel from "./lib/components/ModelPanel.svelte";
  import CronPanel from "./lib/components/CronPanel.svelte";
  import Modal from "./lib/components/Modal.svelte";

  import { api, friendlyError } from "./lib/api";
  import {
    activeSession,
    addPendingPaths,
    clearNotice,
    clearPending,
    clearSessionUnread,
    daemon,
    loadingHistory,
    loadingProject,
    markSessionUnread,
    messages,
    models,
    notice,
    notify,
    pendingAttachments,
    projectState,
    running,
    runningChats,
    runStatus,
    sessions,
    setSessionRunning,
    unreadSessions,
  } from "./lib/stores";
  import {
    DM_CHAT_ID,
    type ChatMessage,
    type CommandResult,
    type GeneratedFile,
    type ProgressPayload,
    type SessionInfo,
    type StreamPayload,
    type UsageData,
  } from "./lib/types";

  let showProject = false;
  let showModels = false;
  let showCronPanel = false;
  let modelsLoading = false;
  let modalTitle = "";
  let modalBody = "";
  let unlistenStream: UnlistenFn | undefined;
  let unlistenDrag: UnlistenFn | undefined;

  // Streaming chunks are coalesced before they reach the store: painting
  // every chunk froze the window while a response was streaming in.
  const CHUNK_FLUSH_MS = 60;
  let pendingChunk = "";
  let chunkFlushTimer: ReturnType<typeof setTimeout> | undefined;

  function newId(): string {
    if (typeof crypto !== "undefined" && "randomUUID" in crypto) {
      return crypto.randomUUID();
    }
    return `${Date.now()}-${Math.random().toString(16).slice(2)}`;
  }

  async function refreshDaemon() {
    try {
      daemon.set(await api.daemonStatus());
    } catch (error) {
      daemon.set({
        online: false,
        socket_path: "",
        latency_ms: null,
        error: friendlyError(error),
      });
    }
  }

  async function refreshSessions(): Promise<SessionInfo[]> {
    try {
      const list = await api.listSessions();
      const withDm = list.some((session) => session.chat_id === DM_CHAT_ID)
        ? list
        : [
            {
              chat_id: DM_CHAT_ID,
              name: "dm",
              message_count: 0,
              active: false,
              cold: false,
            },
            ...list,
          ];
      sessions.set(withDm);
      const current = get(activeSession);
      if (current) {
        const updated = withDm.find((session) => session.chat_id === current.chat_id);
        if (updated) activeSession.set(updated);
      }
      return withDm;
    } catch (error) {
      notify("error", friendlyError(error));
      await refreshDaemon();
      return get(sessions);
    }
  }

  async function loadHistory(chatId: number) {
    const history = await api.loadHistory(chatId);
    messages.set(
      history.map((message, index) => ({
        id: `${chatId}-history-${index}`,
        role: message.sender === "Aurelia" ? "assistant" : "user",
        text: message.text,
        timestamp: message.timestamp,
      })),
    );
  }

  async function refreshProject(chatId: number) {
    loadingProject.set(true);
    try {
      projectState.set(await api.getProjectState(chatId));
    } catch (error) {
      notify("error", friendlyError(error));
    } finally {
      loadingProject.set(false);
    }
  }

  function runSeenKey(chatId: number): string {
    return `aurelia.runSeen.${chatId}`;
  }

  async function restoreRuns(chatId: number) {
    try {
      const runs = await api.listRuns(chatId);
      const active = runs.find((run) => run.state === "running");
      if (active) {
        setSessionRunning(chatId, true);
        await api.attachRun(chatId, active.run_id, 0);
      }
      const seen = localStorage.getItem(runSeenKey(chatId)) ?? "";
      for (const run of runs) {
        if (run.state !== "running" && run.completed_at && run.completed_at > seen) {
          markSessionUnread(chatId);
          break;
        }
      }
    } catch {
      // An offline or older daemon must not block opening the session.
    }
  }

  async function restoreUnread(list: SessionInfo[]) {
    await Promise.all(
      list.map(async (session) => {
        try {
          const runs = await api.listRuns(session.chat_id);
          const seen = localStorage.getItem(runSeenKey(session.chat_id)) ?? "";
          const latest = runs
            .filter((run) => run.state !== "running" && run.completed_at)
            .map((run) => run.completed_at as string)
            .sort()
            .pop();
          if (!latest) return;
          if (seen === "") {
            localStorage.setItem(runSeenKey(session.chat_id), latest);
            return;
          }
          if (latest > seen) markSessionUnread(session.chat_id);
        } catch {
          // Ignore per-session failures during boot.
        }
      }),
    );
  }

  async function selectSession(session: SessionInfo) {
    activeSession.set(session);
    running.set(get(runningChats).has(session.chat_id));
    localStorage.setItem("aurelia.lastChatId", String(session.chat_id));
    messages.set([]);
    runStatus.set("");
    loadingHistory.set(true);

    try {
      await api.openSession(session.chat_id);
      await loadHistory(session.chat_id);
      await refreshProject(session.chat_id);
      await restoreFiles(session.chat_id);
      await restoreRuns(session.chat_id);
      clearSessionUnread(session.chat_id);
      localStorage.setItem(runSeenKey(session.chat_id), new Date().toISOString());
    } catch (error) {
      notify("error", friendlyError(error));
    } finally {
      loadingHistory.set(false);
    }
  }

  async function refreshAll() {
    await refreshDaemon();
    const list = await refreshSessions();
    const current = get(activeSession);
    if (current) {
      await refreshProject(current.chat_id);
      return;
    }
    const target = list[0];
    if (target) await selectSession(target);
  }

  async function boot() {
    await refreshDaemon();
    const list = await refreshSessions();
    const status = get(daemon);
    if (status?.online === false || list.length === 0) return;
    await restoreUnread(list);

    const saved = Number(localStorage.getItem("aurelia.lastChatId"));
    const savedSession = Number.isFinite(saved)
      ? list.find((session) => session.chat_id === saved)
      : undefined;
    const dmSession = list.find((session) => session.chat_id === DM_CHAT_ID);
    const target = savedSession ?? dmSession ?? list[0];

    if (target) await selectSession(target);
  }

  function formatProgress(progress: ProgressPayload): string {
    if (progress.tool_done) return "Ferramenta concluída";
    if (progress.tool_name) {
      return progress.detail
        ? `${progress.tool_name} · ${progress.detail}`
        : progress.tool_name;
    }

    switch (progress.state) {
      case "working":
        return "Trabalhando…";
      case "waiting":
        return "Aguardando o modelo…";
      case "stall_warning":
        return "O modelo está a demorar…";
      case "stall_urgent":
        return "Ainda a aguardar resposta…";
      case "done":
        return "Concluído";
      case "canceled":
        return "Cancelado";
      case "failed":
        return "Falhou";
      default:
        return progress.detail || "A processar…";
    }
  }

  function lastStreamingAssistantIndex(list: ChatMessage[]): number {
    for (let index = list.length - 1; index >= 0; index -= 1) {
      if (list[index].role === "assistant" && list[index].streaming) return index;
    }
    return -1;
  }

  function isToolChunk(text: string): boolean {
    const trimmed = text.trim();
    return trimmed.startsWith("🔧 ") || trimmed === "✅ tool_done";
  }

  function appendChunk(text: string) {
    if (isToolChunk(text)) return;

    // Coalesce streaming chunks: the daemon emits them far faster than the
    // screen can paint, and every chunk used to trigger a full re-render of
    // the transcript (and a markdown re-parse of the growing message), which
    // left the window unresponsive while a response streamed in.
    pendingChunk += text;
    if (chunkFlushTimer) return;
    chunkFlushTimer = setTimeout(flushChunk, CHUNK_FLUSH_MS);
  }

  function flushChunk() {
    chunkFlushTimer = undefined;
    if (!pendingChunk) return;
    const chunk = pendingChunk;
    pendingChunk = "";

    messages.update((current) => {
      const next = [...current];
      const index = lastStreamingAssistantIndex(next);
      if (index === -1) {
        next.push({
          id: newId(),
          role: "assistant",
          text: chunk,
          streaming: true,
        });
      } else {
        next[index] = { ...next[index], text: next[index].text + chunk };
      }
      return next;
    });
  }

  function replaceAssistant(text: string) {
    // The final message replaces the streamed text: drop any chunk still
    // pending so it is not appended on top of the final text.
    pendingChunk = "";
    if (chunkFlushTimer) {
      clearTimeout(chunkFlushTimer);
      chunkFlushTimer = undefined;
    }
    messages.update((current) => {
      const next = [...current];
      const index = lastStreamingAssistantIndex(next);
      if (index === -1) {
        next.push({
          id: newId(),
          role: "assistant",
          text,
          streaming: true,
        });
      } else {
        next[index] = { ...next[index], text };
      }
      return next;
    });
  }

  function finishStreamingAssistant() {
    messages.update((current) =>
      current
        .filter(
          (message) =>
            !(
              message.role === "assistant" &&
              message.streaming &&
              message.text.trim() === ""
            ),
        )
        .map((message) =>
          message.streaming ? { ...message, streaming: false } : message,
        ),
    );
  }

  async function afterTurn(chatId: number) {
    await Promise.all([refreshDaemon(), refreshSessions(), refreshProject(chatId)]);
  }

  function handleStreamEvent(payload: StreamPayload) {
    const terminal =
      payload.kind === "done" || payload.kind === "cancelled" || payload.kind === "error";
    const session = get(activeSession);
    const isActive = session !== null && payload.chat_id === session.chat_id;

    if (terminal) {
      setSessionRunning(payload.chat_id, false);
      if (!isActive) {
        markSessionUnread(payload.chat_id);
        const target = get(sessions).find((item) => item.chat_id === payload.chat_id);
        const label = target
          ? target.chat_id === DM_CHAT_ID
            ? "DM"
            : target.name
          : "sessão";
        const outcome =
          payload.kind === "error"
            ? "terminou com erro"
            : payload.kind === "cancelled"
              ? "foi cancelada"
              : "terminou";
        void api.notifyRun("Aurelia", `A ${label} ${outcome}.`).catch(() => {});
        void refreshSessions();
        return;
      }
      clearSessionUnread(payload.chat_id);
      localStorage.setItem(runSeenKey(payload.chat_id), new Date().toISOString());
    } else if (!isActive) {
      return;
    }

    switch (payload.kind) {
      case "chunk":
        appendChunk(payload.text);
        break;
      case "message":
        replaceAssistant(payload.text);
        break;
      case "progress":
        runStatus.set(formatProgress(payload.progress));
        break;
      case "file":
        appendFileCard(payload.file);
        break;
      case "done":
        flushChunk();
        runStatus.set("");
        finishStreamingAssistant();
        void afterTurn(payload.chat_id);
        break;
      case "cancelled":
        flushChunk();
        runStatus.set("");
        finishStreamingAssistant();
        messages.update((current) => [
          ...current,
          {
            id: newId(),
            role: "system",
            text: "Resposta cancelada.",
          },
        ]);
        void afterTurn(payload.chat_id);
        break;
      case "error":
        flushChunk();
        runStatus.set("");
        finishStreamingAssistant();
        messages.update((current) => [
          ...current,
          {
            id: newId(),
            role: "error",
            text: payload.message,
          },
        ]);
        notify("error", payload.message);
        void afterTurn(payload.chat_id);
        break;
    }
  }

  async function send(text: string): Promise<boolean> {
    const session = get(activeSession);
    if (!session) {
      notify("error", "Nenhuma sessão ativa.");
      return false;
    }
    if (get(runningChats).has(session.chat_id)) {
      notify("info", "Aguarde a resposta atual desta sessão.");
      return false;
    }
    if (get(daemon)?.online !== true) {
      notify("error", "O daemon está offline.");
      await refreshDaemon();
      return false;
    }

    const trimmed = text.trim();
    if (/^\/(help|status|model|cwd|mode|agents|reset|new|usage|cron|stop)(\s|$)/i.test(trimmed)) {
      try {
        const result = await api.runCommand(session.chat_id, trimmed);
        const response = result.text;
        if (/^\/(reset|new)(\s|$)/i.test(trimmed)) {
          notify("info", response || "Sessão reiniciada.");
          await loadHistory(session.chat_id);
          await refreshProject(session.chat_id);
        } else {
          messages.update((current) => [
            ...current,
            { id: newId(), role: "user", text: trimmed },
            { id: newId(), role: "assistant", text: response || "Comando executado." },
          ]);
          if (/^\/cwd(\s|$)/i.test(trimmed)) {
            await refreshProject(session.chat_id);
          }
        }
        return true;
      } catch (error) {
        notify("error", friendlyError(error));
        return false;
      }
    }

    const pending = get(pendingAttachments);
    const documents = pending.filter((attachment) => attachment.kind === "document");
    if (documents.length > 0 && !get(projectState)?.cwd) {
      notify(
        "error",
        "Defina um projeto antes de anexar documentos: eles são copiados para <projeto>/uploads.",
      );
      return false;
    }

    const images = pending
      .filter((attachment) => attachment.kind === "image")
      .map((attachment) => ({
        path: attachment.path,
        media_type: attachment.media_type,
      }));
    const attachments = documents.map((attachment) => ({
      path: attachment.path,
      name: attachment.name,
    }));

    messages.update((current) => [
      ...current,
      { id: newId(), role: "user", text },
      { id: newId(), role: "assistant", text: "", streaming: true },
    ]);
    setSessionRunning(session.chat_id, true);
    runStatus.set(pending.length > 0 ? "A enviar anexos…" : "Pensando…");

    try {
      await api.sendMessage(session.chat_id, text, images, attachments);
      clearPending();
      return true;
    } catch (error) {
      setSessionRunning(session.chat_id, false);
      finishStreamingAssistant();
      const message = friendlyError(error);
      messages.update((current) => [
        ...current,
        { id: newId(), role: "error", text: message },
      ]);
      notify("error", message);
      return false;
    }
  }

  async function cancel() {
    const session = get(activeSession);
    if (!session) return;
    try {
      await api.cancelRun(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function createSession(name: string) {
    try {
      const created = await api.createSession(name);
      const list = await refreshSessions();
      const target = list.find((session) => session.chat_id === created.chat_id) ?? created;
      await selectSession(target);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function deleteSession(session: SessionInfo) {
    const accepted = await confirmDialog(
      `Eliminar a sessão "${session.name}"? O histórico desta sessão deixa de estar disponível.`,
      { title: "Eliminar sessão", kind: "warning" },
    );
    if (!accepted) return;

    const wasActive = get(activeSession)?.chat_id === session.chat_id;
    try {
      await api.deleteSession(session.chat_id);
      const list = await refreshSessions();
      if (wasActive) {
        // Move to another session (the DM by preference) so the transcript
        // never points at a session that no longer exists.
        const target =
          list.find((entry) => entry.chat_id === DM_CHAT_ID) ?? list[0] ?? null;
        if (target) {
          await selectSession(target);
        } else {
          activeSession.set(null);
          messages.set([]);
        }
      }
      notify("info", `Sessão "${session.name}" eliminada.`);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function renameSession(session: SessionInfo, name: string) {
    const trimmed = name.trim();
    if (!trimmed || trimmed === session.name) return;
    try {
      await api.renameSession(session.chat_id, trimmed);
      await refreshSessions();
      const current = get(activeSession);
      if (current && current.chat_id === session.chat_id) {
        activeSession.set({ ...current, name: trimmed });
      }
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function loadModels() {
    modelsLoading = true;
    try {
      models.set(await api.getModels());
    } catch (error) {
      notify("error", friendlyError(error));
    } finally {
      modelsLoading = false;
    }
  }

  async function openProjectPanel() {
    showProject = true;
    showModels = false;
    showCronPanel = false;
    const session = get(activeSession);
    if (!session) return;
    if (get(models).length === 0) {
      await loadModels();
    }
    await refreshProject(session.chat_id);
  }

  async function openModelsPanel() {
    showModels = true;
    showProject = false;
    showCronPanel = false;
    const session = get(activeSession);
    if (!session) return;
    if (get(models).length === 0) {
      await loadModels();
    }
    await refreshProject(session.chat_id);
  }

  async function setCwd(path: string) {
    const session = get(activeSession);
    if (!session) return;

    try {
      const result = await api.runCommand(session.chat_id, `/cwd ${path}`);
      const response = result.text;
      notify("info", response || "Projeto atualizado.");
      await refreshProject(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function clearCwd() {
    const session = get(activeSession);
    if (!session) return;

    try {
      const result = await api.runCommand(session.chat_id, "/cwd clear");
      const response = result.text;
      notify("info", response || "Projeto removido.");
      await refreshProject(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function setModel(provider: string, id: string) {
    const session = get(activeSession);
    if (!session) return;

    try {
      const result = await api.runCommand(session.chat_id, `/model ${provider}/${id}`);
      const response = result.text;
      notify("info", response || "Modelo atualizado.");
      await loadHistory(session.chat_id);
      await refreshProject(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function setAutoModel() {
    const session = get(activeSession);
    if (!session) return;

    try {
      const result = await api.runCommand(session.chat_id, "/model auto");
      const response = result.text;
      notify("info", response || "Modelo PI default ativado.");
      await loadHistory(session.chat_id);
      await refreshProject(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function showStatus() {
    const session = get(activeSession);
    if (!session) return;
    try {
      modalTitle = "Status";
      modalBody = (await api.runCommand(session.chat_id, "/status")).text || "Sem resposta.";
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  function appendFileCard(file: GeneratedFile) {
    messages.update((current) => {
      if (current.some((message) => message.files?.some((item) => item.path === file.path))) {
        return current;
      }
      return [
        ...current,
        { id: `file-${file.path}`, role: "assistant", text: "", files: [file] },
      ];
    });
  }

  async function restoreFiles(chatId: number) {
    try {
      const files = await api.listFiles(chatId);
      for (const file of files) appendFileCard(file);
    } catch {
      // Older daemons do not expose file_list; the live event still works.
    }
  }

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function downloadGeneratedFile(file: GeneratedFile) {
    const session = get(activeSession);
    if (!session) return;
    try {
      const destination = await save({
        title: "Guardar ficheiro",
        defaultPath: file.name,
      });
      if (!destination) return;
      const bytes = await api.downloadFile(session.chat_id, file.path, destination);
      notify("info", `Ficheiro guardado (${formatBytes(bytes)}).`);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  function formatUsageResult(result: CommandResult): string {
    const data = result.data as UsageData | undefined;
    if (!data) return result.text;
    return [
      `🧠 Contexto: ${data.context_tokens} / ${data.context_window} tokens (${data.context_usage_pct.toFixed(0)}%)`,
      `💵 Custo acumulado: $${data.cost_usd.toFixed(4)}`,
      `📊 Billing: in ${data.input_tokens} · out ${data.output_tokens} tokens`,
      `Respostas: ${data.assistant_messages} · Mensagens: ${data.total_messages}`,
    ].join("\n");
  }

  async function showUsage() {
    const session = get(activeSession);
    if (!session) return;
    try {
      const result = await api.runCommand(session.chat_id, "/usage");
      modalTitle = "Uso da sessão";
      modalBody = formatUsageResult(result);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  function openCronPanel() {
    showCronPanel = true;
    showProject = false;
    showModels = false;
  }

  async function showProfiles() {
    const session = get(activeSession);
    if (!session) return;
    try {
      modalTitle = "Perfis";
      modalBody = (await api.runCommand(session.chat_id, "/agents")).text || "Sem resposta.";
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function showHelp() {
    const session = get(activeSession);
    if (!session) return;
    try {
      modalTitle = "Ajuda";
      modalBody = (await api.runCommand(session.chat_id, "/help")).text || "Sem resposta.";
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  async function resetSession() {
    const session = get(activeSession);
    if (!session) return;

    const accepted = await confirmDialog(
      "Reiniciar a sessão? O contexto PI atual será apagado.",
      { title: "Reiniciar sessão", kind: "warning" },
    );
    if (!accepted) return;

    try {
      const result = await api.runCommand(session.chat_id, "/reset");
      const response = result.text;
      notify("info", response || "Sessão reiniciada.");
      await loadHistory(session.chat_id);
      await refreshProject(session.chat_id);
    } catch (error) {
      notify("error", friendlyError(error));
    }
  }

  onMount(() => {
    listen<StreamPayload>("aurelia://stream", (event) =>
      handleStreamEvent(event.payload),
    )
      .then((unlisten) => {
        unlistenStream = unlisten;
      })
      .catch((error) => notify("error", friendlyError(error)));

    getCurrentWebview()
      .onDragDropEvent((event) => {
        if (event.payload.type === "drop") {
          addPendingPaths(event.payload.paths);
        }
      })
      .then((unlisten) => {
        unlistenDrag = unlisten;
      })
      .catch(() => {});

    void boot();

    return () => {
      unlistenStream?.();
      unlistenDrag?.();
    };
  });
</script>

<svelte:window
  on:keydown={(event) => {
    if (event.key !== "Escape") return;
    if (modalBody) {
      modalBody = "";
    } else if (showProject) {
      showProject = false;
    }
  }}
/>

<div class="app-shell">
  <Sidebar
    sessions={$sessions}
    activeSession={$activeSession}
    daemon={$daemon}
    project={$projectState}
    running={$running}
    runningChats={$runningChats}
    unreadChats={$unreadSessions}
    onSelect={selectSession}
    onCreate={createSession}
    onDelete={deleteSession}
    onRename={renameSession}
    onRefresh={refreshAll}
    onShowProject={openProjectPanel}
    onShowModels={openModelsPanel}
    onShowStatus={showStatus}
    onShowUsage={showUsage}
    onShowCron={openCronPanel}
    onShowProfiles={showProfiles}
    onShowHelp={showHelp}
    onReset={resetSession}
  />

  <main class="main-panel">
    <ChatHeader
      session={$activeSession}
      project={$projectState}
      daemon={$daemon}
      running={$running}
      runStatus={$runStatus}
    />

    {#if $activeSession?.cold}
      <div class="cold-session-banner" role="status">
        <div>
          <strong>Sessão interrompida.</strong>
          O histórico está salvo; podes continuar a partir daqui. Nenhuma retoma
          automática foi feita.
        </div>
      </div>
    {/if}

    {#if $daemon && !$daemon.online}
      <div class="offline-banner">
        <div>
          <strong>Daemon offline.</strong>
          O cliente não encontrou o socket em <code>{$daemon.socket_path || "~/.aurelia/aurelia.sock"}</code>.
          Inicie o serviço com <code>make deploy</code> no repositório ou
          <code>launchctl kickstart -k gui/$(id -u)/com.aurelia.agent</code>.
        </div>
        <button class="primary small" on:click={refreshAll}>Tentar novamente</button>
      </div>
    {/if}

    <Transcript
      messages={$messages}
      runStatus={$runStatus}
      running={$running}
      loading={$loadingHistory}
      onDownload={downloadGeneratedFile}
    />

    <Composer
      running={$running}
      disabled={$daemon?.online !== true || !$activeSession}
      onSend={send}
      onCancel={cancel}
    />
  </main>

  {#if showProject}
    <ProjectPanel
      project={$projectState}
      models={$models}
      modelsLoading={modelsLoading}
      loading={$loadingProject}
      running={$running}
      onSetCwd={setCwd}
      onClearCwd={clearCwd}
      onSetModel={setModel}
      onSetAutoModel={setAutoModel}
      onRefresh={() => {
        const session = get(activeSession);
        if (session) void refreshProject(session.chat_id);
      }}
      onClose={() => (showProject = false)}
    />
  {/if}

  {#if showModels}
    <ModelPanel
      models={$models}
      modelsLoading={modelsLoading}
      currentModel={$projectState?.model ?? ""}
      running={$running}
      onSetModel={setModel}
      onSetAutoModel={setAutoModel}
      onRefresh={loadModels}
      onClose={() => (showModels = false)}
    />
  {/if}

  {#if showCronPanel && $activeSession}
    <CronPanel
      chatId={$activeSession.chat_id}
      onClose={() => (showCronPanel = false)}
    />
  {/if}

  {#if modalBody}
    <Modal title={modalTitle} body={modalBody} onClose={() => (modalBody = "")} />
  {/if}

  {#if $notice}
    <div class="notice {$notice.kind}" role="status">
      <span>{$notice.text}</span>
      <button class="icon-button" title="Fechar" on:click={clearNotice}>×</button>
    </div>
  {/if}
</div>
