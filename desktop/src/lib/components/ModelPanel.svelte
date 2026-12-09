<script lang="ts">
  import type { ModelEntry } from "../types";

  export let models: ModelEntry[] = [];
  export let modelsLoading = false;
  export let currentModel = "";
  export let running = false;
  export let onSetModel: (provider: string, id: string) => void | Promise<void> = () => {};
  export let onSetAutoModel: () => void | Promise<void> = () => {};
  export let onRefresh: () => void | Promise<void> = () => {};
  export let onClose: () => void = () => {};

  let search = "";
  let provider = "all";

  $: providers = [...new Set(models.map((model) => model.provider))].sort();
  $: query = search.trim().toLowerCase();
  $: filtered = models.filter((model) => {
    if (provider !== "all" && model.provider !== provider) return false;
    return `${model.provider}/${model.id}`.toLowerCase().includes(query);
  });
  $: visible = filtered.slice(0, 150);

  function isCurrent(model: ModelEntry): boolean {
    return currentModel === model.id || currentModel === `${model.provider}/${model.id}`;
  }

  async function choose(model: ModelEntry) {
    await onSetModel(model.provider, model.id);
  }
</script>

<div class="project-panel model-panel">
  <header class="panel-header">
    <div>
      <h2>Modelos</h2>
      <p>Catálogo do PI para esta sessão</p>
    </div>
    <button class="icon-button" title="Fechar" on:click={onClose}>×</button>
  </header>

  <div class="panel-body">
    <section>
      <div class="section-title">
        <span>Modelo atual</span>
        <span class="muted">{currentModel || "—"}</span>
      </div>
      <div class="inline-actions">
        <button class="ghost small" on:click={onSetAutoModel} disabled={running}>
          PI default
        </button>
        <button class="ghost small" on:click={onRefresh} disabled={modelsLoading}>
          {modelsLoading ? "A atualizar…" : "Atualizar catálogo"}
        </button>
      </div>
    </section>

    <section>
      <input
        class="search"
        bind:value={search}
        placeholder="Filtrar por provider ou modelo…"
        spellcheck="false"
        autocomplete="off"
      />
      <div class="provider-chips">
        <button class:active={provider === "all"} on:click={() => (provider = "all")}>
          Todos
        </button>
        {#each providers as item (item)}
          <button class:active={provider === item} on:click={() => (provider = item)}>
            {item}
          </button>
        {/each}
      </div>
    </section>

    <section>
      <div class="section-title">
        <span>Disponíveis</span>
        <span class="muted">{filtered.length}</span>
      </div>
      <div class="model-list">
        {#if modelsLoading}
          <p class="hint model-loading">A carregar catálogo de modelos…</p>
        {/if}
        {#each visible as model (model.provider + "/" + model.id)}
          <button
            class="model-row"
            class:current={isCurrent(model)}
            on:click={() => choose(model)}
            disabled={running}
          >
            <span class="model-provider">{model.provider}</span>
            <span class="model-id">{model.id}</span>
            {#if isCurrent(model)}<span class="model-current">atual</span>{/if}
          </button>
        {/each}
        {#if visible.length === 0 && !modelsLoading}
          <p class="hint">Nenhum modelo encontrado.</p>
        {/if}
        {#if filtered.length > visible.length}
          <p class="hint">… e mais {filtered.length - visible.length} modelos. Usa a pesquisa para filtrar.</p>
        {/if}
      </div>
    </section>
  </div>
</div>
