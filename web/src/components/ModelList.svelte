<script lang="ts">
  // The model list page (/): the models of the workspace with their state,
  // and the "new model" form, which creates the model and opens it.
  import { onMount } from 'svelte';
  import { hasKey, t } from '../lib/i18n';
  import { list, RequestError } from '../lib/list.svelte';
  import { checkModelName, checkTextureSize, defaultTextureSize, modelHref, textureSizeAfterKindChange } from '../lib/ops';
  import type { Kind } from '../lib/types';
  import Icon from './Icon.svelte';

  const KINDS: Kind[] = ['entity', 'block', 'item'];
  const uid = $props.id();

  let kind = $state<Kind>('entity');
  let name = $state('');
  // Number inputs give null while they are empty.
  let width = $state<number | null>(defaultTextureSize('entity')[0]);
  let height = $state<number | null>(defaultTextureSize('entity')[1]);
  let busy = $state(false);
  let failure = $state('');

  const models = $derived([...list.models].sort((a, b) => a.id.localeCompare(b.id)));
  const newId = $derived(`${kind}/${name}`);
  const nameError = $derived(name === '' ? null : checkModelName(name));
  const exists = $derived(name !== '' && list.models.some((m) => m.id === newId));
  const sizeError = $derived(checkTextureSize(width ?? Number.NaN, height ?? Number.NaN));
  const ready = $derived(name !== '' && nameError === null && !exists && sizeError === null && list.status === 'open' && !busy);

  onMount(() => {
    list.connect();
    // The server answers `list` on request: ask again when the tab comes back.
    const refresh = () => list.refresh();
    window.addEventListener('focus', refresh);
    return () => {
      window.removeEventListener('focus', refresh);
      list.disconnect();
    };
  });

  function changeKind(next: Kind): void {
    const [w, h] = textureSizeAfterKindChange(kind, next, [width ?? 0, height ?? 0]);
    kind = next;
    width = w;
    height = h;
  }

  function errorText(err: unknown): string {
    if (err instanceof RequestError) {
      const key = `error.${err.code}`;
      return hasKey(key) ? t(key) : err.message;
    }
    return err instanceof Error ? err.message : String(err);
  }

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!ready || width === null || height === null) return;
    busy = true;
    failure = '';
    try {
      const id = await list.create(kind, name, [width, height]);
      location.assign(modelHref(id));
    } catch (err) {
      failure = t('new.failed', { error: errorText(err) });
      busy = false;
    }
  }
</script>

<svelte:head>
  <title>{t('app.title')}</title>
</svelte:head>

<div class="page">
  <main>
    <header class="top">
      <h1>{t('app.title')}</h1>
      <span class="conn {list.status}" role="status">{t(`conn.${list.status}`)}</span>
    </header>

    <section aria-labelledby="{uid}-models">
      <div class="section-head">
        <h2 id="{uid}-models">{t('list.heading')}</h2>
        {#if list.loaded}<span class="dim">{t('list.count', { n: models.length })}</span>{/if}
        <span class="grow"></span>
        <button
          type="button"
          class="icon-btn"
          aria-label={t('list.refresh')}
          title={t('list.refresh')}
          disabled={list.status !== 'open'}
          onclick={() => list.refresh()}><Icon name="refresh" /></button
        >
      </div>
      {#if !list.loaded}
        <p class="dim">{t('list.loading')}</p>
      {:else if models.length === 0}
        <p class="dim">{t('list.empty')}</p>
      {:else}
        <table class="models">
          <thead>
            <tr>
              <th scope="col">{t('list.col.id')}</th>
              <th scope="col">{t('list.col.name')}</th>
              <th scope="col">{t('list.col.kind')}</th>
              <th scope="col">{t('list.col.state')}</th>
            </tr>
          </thead>
          <tbody>
            {#each models as m (m.id)}
              <tr>
                <td><a class="mono" href={modelHref(m.id)} title={t('list.openTitle', { id: m.id })}>{m.id}</a></td>
                <td>{m.name}</td>
                <td>{t(`kind.${m.kind}`)}</td>
                <td>
                  <div class="state">
                    {#if m.lock === 'claude'}
                      <span class="badge claude">{t('list.lock.claude')}</span>
                    {:else if m.lock === 'human'}
                      <span class="badge human">{t('list.lock.human')}</span>
                    {/if}
                    {#if !m.saved}<span class="badge unsaved">{t('list.unsaved')}</span>{/if}
                    {#if m.viewers > 0}<span class="badge">{t('list.viewers', { n: m.viewers })}</span>{/if}
                    {#if m.loaded}<span class="badge">{t('list.loaded')}</span>{/if}
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </section>

    <section aria-labelledby="{uid}-new">
      <div class="section-head">
        <h2 id="{uid}-new">{t('new.heading')}</h2>
      </div>
      <form class="new" onsubmit={submit}>
        <div class="frow">
          <label class="lbl" for="{uid}-kind">{t('new.kind')}</label>
          <div class="fctl">
            <select id="{uid}-kind" value={kind} disabled={busy} onchange={(e) => changeKind(e.currentTarget.value as Kind)}>
              {#each KINDS as k (k)}<option value={k}>{t(`kind.${k}`)}</option>{/each}
            </select>
          </div>
        </div>

        <div class="frow">
          <label class="lbl" for="{uid}-name">{t('new.name')}</label>
          <div class="fctl">
            <input
              id="{uid}-name"
              type="text"
              class="mono"
              bind:value={name}
              disabled={busy}
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              aria-invalid={nameError !== null || exists}
              aria-describedby="{uid}-name-help"
            />
            <p id="{uid}-name-help" class="help" class:error={nameError !== null || exists}>
              {#if nameError}{nameError}{:else if exists}{t('new.exists')}{:else if name}{t('new.idPreview', { id: newId })}{:else}{t('new.nameHint')}{/if}
            </p>
          </div>
        </div>

        <div class="frow" role="group" aria-labelledby="{uid}-size">
          <span class="lbl" id="{uid}-size">{t('new.textureSize')}</span>
          <div class="fctl">
            <div class="size-inputs">
              <input
                type="number"
                min="1"
                max="4096"
                step="1"
                aria-label={t('new.width')}
                bind:value={width}
                disabled={busy}
                aria-invalid={sizeError !== null}
                aria-describedby="{uid}-size-help"
              />
              <span aria-hidden="true">×</span>
              <input
                type="number"
                min="1"
                max="4096"
                step="1"
                aria-label={t('new.height')}
                bind:value={height}
                disabled={busy}
                aria-invalid={sizeError !== null}
                aria-describedby="{uid}-size-help"
              />
            </div>
            <p id="{uid}-size-help" class="help" class:error={sizeError !== null}>{sizeError ?? t('new.sizeHint')}</p>
          </div>
        </div>

        <div class="frow">
          <span></span>
          <div class="fctl">
            <button type="submit" class="primary" disabled={!ready}>{busy ? t('new.creating') : t('new.submit')}</button>
            {#if failure}<p class="help error" role="alert">{failure}</p>{/if}
          </div>
        </div>
      </form>
    </section>
  </main>

  <footer class="foot">{t('app.unofficial')}</footer>
</div>

<style>
  .page {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: auto;
  }
  main {
    flex: 1;
    width: 100%;
    max-width: 920px;
    margin: 0 auto;
    padding: 24px 24px 16px;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 18px;
  }
  h1 {
    margin: 0;
    font-size: var(--fs-xl);
  }
  .conn {
    padding: 1px 10px;
    border-radius: 10px;
    font-size: var(--fs-sm);
    background: var(--free-bg);
    color: var(--text-dim);
  }
  .conn.open {
    background: var(--human-bg);
    color: var(--text);
  }
  .conn.closed {
    color: var(--warn);
  }
  section {
    margin-bottom: 28px;
  }
  .section-head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 8px;
    padding-bottom: 6px;
    border-bottom: 1px solid var(--border);
  }
  h2 {
    margin: 0;
    font-size: var(--fs-lg);
  }
  .grow {
    flex: 1;
  }
  .models {
    width: 100%;
    border-collapse: collapse;
  }
  .models th {
    padding: 4px 10px;
    font-size: var(--fs-sm);
    font-weight: 600;
    text-align: left;
    color: var(--text-dim);
  }
  .models td {
    padding: 6px 10px;
    border-top: 1px solid var(--border);
    vertical-align: middle;
  }
  .models tbody tr:hover {
    background: var(--hover-bg);
  }
  .state {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .badge {
    padding: 0 7px;
    border-radius: 9px;
    border: 1px solid var(--border);
    font-size: var(--fs-sm);
    line-height: 18px;
    color: var(--text-dim);
  }
  .badge.claude {
    background: var(--claude-bg);
    border-color: var(--claude);
    color: var(--text);
  }
  .badge.human {
    background: var(--human-bg);
    border-color: var(--human);
    color: var(--text);
  }
  .badge.unsaved {
    border-color: var(--warn);
    color: var(--warn);
  }
  .frow {
    display: grid;
    grid-template-columns: 160px minmax(0, 340px);
    align-items: baseline;
    column-gap: 12px;
    margin-bottom: 6px;
  }
  .lbl {
    color: var(--text-dim);
  }
  .fctl select,
  .fctl input[type='text'] {
    width: 100%;
    padding: 4px 8px;
  }
  .size-inputs {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .size-inputs input {
    width: 90px;
    padding: 4px 8px;
  }
  .help {
    margin: 3px 0 6px;
    font-size: var(--fs-sm);
    line-height: var(--lh-text);
    color: var(--text-dim);
  }
  .help.error {
    color: var(--danger);
  }
  .fctl button {
    padding: 5px 16px;
  }
  .foot {
    padding: 12px 24px 16px;
    font-size: var(--fs-sm);
    text-align: center;
    color: var(--text-dim);
  }
</style>
