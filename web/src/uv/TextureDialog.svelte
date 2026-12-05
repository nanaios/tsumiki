<script lang="ts">
  // The dialogs of the UV panel: create a texture (name and size, which
  // default to the model's name and texture space), or resize the current
  // texture (canvas: keep the top-left and crop or extend; scale: nearest
  // neighbour; optionally the model's UV space too). Both send one texture
  // operation. Keys typed here never reach the editor's shortcuts.
  import { onMount, untrack } from 'svelte';
  import { editor } from '../lib/editor.svelte';
  import type { TextureMeta } from '../lib/types';
  import { tr } from './strings';
  import {
    createTextureOp,
    defaultSyncUVSpace,
    defaultTextureName,
    NEW_TEXTURE_ALIAS,
    resizeTextureOp,
    textureNameTaken,
    validResourceName,
    validTextureSize,
    type ResizeMode,
  } from './textureops';

  interface Props {
    kind: 'create' | 'resize';
    /** resize: the texture. */
    texture?: TextureMeta | null;
    onclose: () => void;
  }

  let { kind, texture = null, onclose }: Props = $props();

  const uid = $props.id();
  let dialog = $state<HTMLDialogElement>();
  let first = $state<HTMLInputElement>();
  let busy = $state(false);

  // The form starts from the model (or texture) as it is when the dialog
  // opens; each opening creates a new dialog.
  const doc = editor.doc;
  const initial = untrack(() =>
    kind === 'resize' && texture ? [texture.width, texture.height] : [doc?.texture_size[0] ?? 16, doc?.texture_size[1] ?? 16],
  );
  let name = $state(doc ? defaultTextureName(doc) : 'texture');
  let width = $state(initial[0]);
  let height = $state(initial[1]);
  let mode = $state<ResizeMode>('canvas');
  /** null = follow the server's default for the mode. */
  let syncChoice = $state<boolean | null>(null);
  const sync = $derived(syncChoice ?? (texture && doc ? defaultSyncUVSpace(mode, texture, doc) : false));

  const nameError = $derived(
    kind !== 'create' ? '' : !validResourceName(name) ? tr('texture.nameInvalid') : doc && textureNameTaken(doc, name) ? tr('texture.nameTaken') : '',
  );
  const sizeError = $derived(validTextureSize(width) && validTextureSize(height) ? '' : tr('texture.sizeInvalid'));
  const unchanged = $derived(kind === 'resize' && texture !== null && width === texture.width && height === texture.height && !(sync && doc && (doc.texture_size[0] !== width || doc.texture_size[1] !== height)));

  onMount(() => {
    const d = dialog;
    if (!d) return;
    // The editor's shortcuts listen on window: keep the dialog's keys here.
    const stop = (e: KeyboardEvent) => e.stopPropagation();
    d.addEventListener('keydown', stop);
    d.showModal();
    first?.focus();
    first?.select();
    return () => d.removeEventListener('keydown', stop);
  });

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (busy || nameError || sizeError || unchanged || !editor.canEdit) return;
    busy = true;
    try {
      if (kind === 'create') {
        const n = name.trim();
        const ack = await editor.sendTexture('', [createTextureOp(n, width, height)], tr('label.createTexture', { name: n }));
        if (ack.ok) {
          const id = ack.result?.aliases?.[NEW_TEXTURE_ALIAS];
          if (id) editor.activeTexture = id;
          onclose();
        }
      } else if (texture) {
        const ack = await editor.sendTexture(
          texture.id,
          [resizeTextureOp(width, height, mode, sync)],
          tr('label.resizeTexture', { tex: texture.id, w: width, h: height }),
        );
        if (ack.ok) onclose();
      }
    } finally {
      busy = false;
    }
  }
</script>

<dialog
  bind:this={dialog}
  class="dialog"
  aria-labelledby="{uid}-title"
  oncancel={(e) => {
    e.preventDefault();
    onclose();
  }}
>
  <form onsubmit={submit}>
    <h2 id="{uid}-title">
      {kind === 'create' ? tr('texture.createTitle') : tr('texture.resizeTitle', { tex: texture ? `${texture.id} ${texture.name}` : '' })}
    </h2>
    {#if kind === 'create'}
      <label class="row">
        <span>{tr('texture.name')}</span>
        <input
          bind:this={first}
          bind:value={name}
          class="mono"
          spellcheck="false"
          autocomplete="off"
          maxlength="100"
          aria-invalid={nameError !== ''}
          aria-describedby="{uid}-name-err"
        />
      </label>
      <p class="error" id="{uid}-name-err">{nameError}</p>
    {/if}
    <div class="row">
      <span>{tr('texture.width')} × {tr('texture.height')}</span>
      <span class="size">
        {#if kind === 'create'}
          <input type="number" min="1" max="4096" step="1" bind:value={width} aria-label={tr('texture.width')} />
        {:else}
          <input bind:this={first} type="number" min="1" max="4096" step="1" bind:value={width} aria-label={tr('texture.width')} />
        {/if}
        <span class="dim">×</span>
        <input type="number" min="1" max="4096" step="1" bind:value={height} aria-label={tr('texture.height')} />
      </span>
    </div>
    <p class="error">{sizeError}</p>
    {#if kind === 'resize'}
      <fieldset>
        <label class="radio"><input type="radio" name="{uid}-mode" value="canvas" bind:group={mode} /> {tr('texture.modeCanvas')}</label>
        <label class="radio"><input type="radio" name="{uid}-mode" value="scale" bind:group={mode} /> {tr('texture.modeScale')}</label>
      </fieldset>
      <label class="radio">
        <input type="checkbox" checked={sync} onchange={(e) => (syncChoice = e.currentTarget.checked)} />
        {tr('texture.uvSpace', { w: validTextureSize(width) ? width : '?', h: validTextureSize(height) ? height : '?' })}
      </label>
    {/if}
    <div class="buttons">
      <button type="button" onclick={onclose}>{tr('common.cancel')}</button>
      <button type="submit" class="primary" disabled={busy || !!nameError || !!sizeError || unchanged || !editor.canEdit}>
        {kind === 'create' ? tr('common.create') : tr('common.apply')}
      </button>
    </div>
  </form>
</dialog>

<style>
  form {
    min-width: min(340px, calc(100vw - 72px));
  }
  .row {
    display: grid;
    grid-template-columns: 110px minmax(0, 1fr);
    align-items: center;
    gap: 8px;
    margin-top: 8px;
  }
  .row input {
    min-width: 0;
  }
  .size {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .size input {
    width: 80px;
  }
  .error {
    min-height: 16px;
    margin: 2px 0 0 118px;
    font-size: var(--fs-sm);
    color: var(--danger);
  }
  fieldset {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 8px 0;
    padding: 0;
    border: 0;
  }
  .radio {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-sm);
  }
</style>
