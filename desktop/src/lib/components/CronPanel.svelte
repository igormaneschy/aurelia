<script lang="ts">
  import { onMount } from "svelte";
  import { confirm as confirmDialog } from "@tauri-apps/plugin-dialog";
  import { api, friendlyError } from "../api";
  import { notify } from "../stores";
  import type { CronJobInfo, CronListData, CronReviewData } from "../types";

  export let chatId: number;
  export let onClose: () => void = () => {};

  let jobs: CronJobInfo[] = [];
  let loading = false;
  let error = "";
  let busyId = "";
  let detailId = "";
  let detail = "";

  async function refresh() {
    loading = true;
    error = "";
    try {
      const result = await api.runCommand(chatId, "/cron list");
      const data = result.data as CronListData | undefined;
      if (data?.jobs) {
        jobs = data.jobs;
      } else {
        jobs = [];
        const text = result.text || "";
        error = text.toLowerCase().includes("unknown command")
          ? "Este daemon ainda não expõe /cron ao desktop. Atualiza o daemon para a versão com o painel de cron."
          : text || "Não foi possível listar os jobs.";
      }
    } catch (cause) {
      error = friendlyError(cause);
    } finally {
      loading = false;
    }
  }

  async function runAction(job: CronJobInfo, action: string) {
    busyId = job.id;
    try {
      const result = await api.runCommand(chatId, `/cron ${action} ${job.id}`);
      notify("info", result.text || "Operação concluída.");
      detail = "";
      detailId = "";
      await refresh();
    } catch (cause) {
      notify("error", friendlyError(cause));
    } finally {
      busyId = "";
    }
  }

  async function remove(job: CronJobInfo) {
    const accepted = await confirmDialog(
      `Apagar o job ${job.id.slice(0, 8)}? Esta ação não pode ser desfeita.`,
      { title: "Apagar cron job", kind: "warning" },
    );
    if (accepted) await runAction(job, "del");
  }

  async function showDetail(job: CronJobInfo) {
    busyId = job.id;
    try {
      const result = await api.runCommand(chatId, `/cron review ${job.id}`);
      const data = result.data as CronReviewData | undefined;
      detailId = job.id;
      detail = data?.job
        ? [
            `ID: ${data.job.id}`,
            `Agenda: ${data.job.schedule}`,
            `Ativo: ${data.job.active ? "sim" : "não"}`,
            `Último estado: ${data.job.last_status || "—"}`,
            data.job.cwd ? `CWD: ${data.job.cwd}` : "",
            data.job.next_run_at ? `Próximo run: ${data.job.next_run_at}` : "",
            "",
            `Prompt:
${data.job.prompt}`,
          ]
            .filter(Boolean)
            .join("\n")
        : result.text || "Sem detalhes.";
    } catch (cause) {
      notify("error", friendlyError(cause));
    } finally {
      busyId = "";
    }
  }

  function shortId(id: string): string {
    return id.length > 8 ? id.slice(0, 8) : id;
  }

  onMount(refresh);
</script>

<div class="project-panel cron-panel">
  <header class="panel-header">
    <div>
      <h2>Cron jobs</h2>
      <p>Agendamentos deste utilizador</p>
    </div>
    <button class="icon-button" title="Fechar" on:click={onClose}>×</button>
  </header>

  <div class="panel-body">
    <section>
      <div class="inline-actions">
        <button class="ghost small" on:click={refresh} disabled={loading}>
          {loading ? "A atualizar…" : "Atualizar"}
        </button>
        <span class="muted">{jobs.length} job{jobs.length === 1 ? "" : "s"}</span>
      </div>
      {#if error}
        <p class="hint error-text">{error}</p>
      {/if}
    </section>

    {#if loading && jobs.length === 0}
      <section><p class="hint">A carregar cron jobs…</p></section>
    {:else if jobs.length === 0 && !error}
      <section>
        <p class="hint">Nenhum job agendado.</p>
        <p class="hint">Cria jobs com <code>/cron add</code> ou <code>/cron once</code> no compositor.</p>
      </section>
    {:else}
      {#each jobs as job (job.id)}
        <section class="cron-job">
          <div class="cron-job-head">
            <strong>{shortId(job.id)}</strong>
            <span class="status-pill" class:online={job.active}>
              {job.active ? "ativo" : "pausado"}
            </span>
          </div>
          <div class="cron-job-meta">{job.schedule}{#if job.next_run_at} · próximo {job.next_run_at}{/if}</div>
          <p class="cron-prompt">{job.prompt || "—"}</p>
          <div class="inline-actions cron-actions">
            <button
              class="ghost small"
              disabled={busyId === job.id}
              on:click={() => runAction(job, job.active ? "pause" : "resume")}
            >
              {job.active ? "Pausar" : "Retomar"}
            </button>
            <button
              class="ghost small danger"
              disabled={busyId === job.id}
              on:click={() => remove(job)}
            >
              Apagar
            </button>
            <button
              class="ghost small"
              disabled={busyId === job.id}
              on:click={() => showDetail(job)}
            >
              Detalhes
            </button>
          </div>
          {#if detailId === job.id && detail}
            <pre class="cron-detail">{detail}</pre>
          {/if}
        </section>
      {/each}
    {/if}
  </div>
</div>
