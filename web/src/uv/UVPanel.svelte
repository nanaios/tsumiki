<script lang="ts">
  // The UV / texture panel (right bottom of the editor). Takes no props and
  // fills its parent; reads and drives the `editor` state.
  //   header   texture selector, "+" (new texture), resize
  //   bar      paint mode: tools, colors, palette (PaintBar)
  //            edit mode: auto UV and the face controls (FaceBar)
  //   canvas   the texture with the UV rectangles (UVCanvas)
  // Without a texture the canvas shows the empty UV space and a button to
  // create one.
  import Icon from '../components/Icon.svelte';
  import { editor } from '../lib/editor.svelte';
  import FaceBar from './FaceBar.svelte';
  import PaintBar from './PaintBar.svelte';
  import { tr } from './strings';
  import TextureDialog from './TextureDialog.svelte';
  import UVCanvas from './UVCanvas.svelte';

  let dialog = $state<'create' | 'resize' | null>(null);

  const doc = $derived(editor.doc);
  const texId = $derived(editor.currentTexture);
  const meta = $derived(doc?.textures.find((x) => x.id === texId) ?? null);
  const loading = $derived.by(() => {
    void editor.texVersion;
    return meta !== null && !editor.textures.has(meta.id);
  });
  /** Entity models only show their first texture. */
  const unused = $derived(doc?.kind === 'entity' && meta !== null && doc.textures[0]?.id !== meta.id);
</script>

<section class="uv" aria-label={tr('panel.label')}>
  <header class="panel-head head">
    <span class="title">{tr('texture.label')}</span>
    {#if doc && doc.textures.length > 0}
      <select
        class="tex"
        value={texId}
        aria-label={tr('texture.label')}
        onchange={(e) => (editor.activeTexture = e.currentTarget.value)}
      >
        {#each doc.textures as x (x.id)}
          <option value={x.id}>{x.id} {x.name} · {x.width}×{x.height}</option>
        {/each}
      </select>
    {/if}
    <span class="grow"></span>
    <button
      type="button"
      class="icon-btn small"
      title={tr('texture.createHint')}
      aria-label={tr('texture.createHint')}
      disabled={!doc || !editor.canEdit}
      onclick={() => (dialog = 'create')}><Icon name="plus" size={14} /></button
    >
    <button
      type="button"
      class="icon-btn small"
      title={tr('texture.resize')}
      aria-label={tr('texture.resize')}
      disabled={!meta || !editor.canEdit}
      onclick={() => (dialog = 'resize')}><Icon name="resize" size={14} /></button
    >
  </header>

  {#if doc}
    {#if editor.mode === 'paint'}
      <PaintBar />
    {:else}
      <FaceBar />
    {/if}
  {/if}

  <div class="body">
    <UVCanvas />
    {#if !doc}
      <p class="message">{tr('texture.noDoc')}</p>
    {:else if doc.textures.length === 0}
      <div class="message">
        <p>{tr('texture.none')}</p>
        <button type="button" class="primary" disabled={!editor.canEdit} onclick={() => (dialog = 'create')}>{tr('texture.create')}</button>
      </div>
    {:else if loading}
      <p class="message small">{tr('texture.loading')}</p>
    {/if}
    {#if editor.mode === 'paint' && doc && !editor.canEdit}
      <p class="note readonly">{tr('view.readOnly')}</p>
    {:else if editor.mode === 'paint' && unused}
      <p class="note">{tr('uv.notBoxTexture')}</p>
    {/if}
  </div>
</section>

{#if dialog === 'create'}
  <TextureDialog kind="create" onclose={() => (dialog = null)} />
{:else if dialog === 'resize' && meta}
  <TextureDialog kind="resize" texture={meta} onclose={() => (dialog = null)} />
{/if}

<style>
  .uv {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    min-height: 0;
    background: var(--bg-panel);
  }
  .head {
    gap: 6px;
  }
  .title {
    flex: none;
  }
  .tex {
    min-width: 0;
    max-width: 60%;
    font-size: 12px;
    text-transform: none;
    letter-spacing: normal;
    font-weight: normal;
  }
  .grow {
    flex: 1;
  }
  .body {
    position: relative;
    flex: 1;
    min-height: 60px;
  }
  .message {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    margin: 0;
    padding: 16px;
    text-align: center;
    color: var(--text-dim);
    background: rgba(26, 27, 31, 0.72);
    pointer-events: none;
  }
  .message p {
    margin: 0;
  }
  .message button {
    pointer-events: auto;
  }
  .message.small {
    inset: auto 0 28px 0;
    padding: 4px;
    background: none;
  }
  .note {
    position: absolute;
    left: 6px;
    right: 6px;
    top: 34px;
    margin: 0;
    padding: 3px 8px;
    font-size: 11px;
    border-radius: var(--radius);
    background: rgba(47, 48, 55, 0.92);
    color: var(--text-dim);
    pointer-events: none;
  }
  .note.readonly {
    background: var(--claude-bg);
    color: var(--text);
  }
</style>
