<script lang="ts">
  // The edit-mode bar of the UV panel: "Auto UV" for the selected cubes (or
  // all cubes), and for per-face models the face controls of the selected
  // cubes: which face (or all), its texture and its UV rotation. Box UV
  // models show how to drag instead. Takes no props.
  import { editor } from '../lib/editor.svelte';
  import { DIRS, type Dir } from '../lib/types';
  import { uvState } from './state.svelte';
  import { tr } from './strings';
  import { autoUVOp, cubesTarget, faceRotationOp, faceTarget, faceTextureOp, faceValues, ROTATIONS, uvCubeIds } from './uvedit';

  const doc = $derived(editor.doc);
  const ids = $derived(doc ? uvCubeIds(doc, editor.selection) : []);
  const cubeCount = $derived(doc ? Object.keys(doc.cubes).length : 0);
  const perFace = $derived(doc?.uv_mode === 'per_face');
  const dir = $derived(uvState.activeDir);
  const values = $derived(doc && perFace && ids.length > 0 ? faceValues(doc, ids, dir) : null);

  function autoUV(): void {
    if (!doc) return;
    const target = ids.length > 0 ? cubesTarget(ids) : tr('label.allCubes');
    void editor.sendEdit([autoUVOp(ids)], tr('label.autoUV', { target }));
  }

  function setDir(v: string): void {
    uvState.activeDir = v === 'all' ? 'all' : (v as Dir);
  }

  function setTexture(v: string): void {
    if (!doc || v === '?') return;
    const target = faceTarget(ids, dir);
    const label = v ? tr('label.faceTexture', { target, tex: v }) : tr('label.faceTextureNone', { target });
    void editor.sendEdit([faceTextureOp(ids, dir, v)], label);
  }

  function setRotation(v: string): void {
    if (!doc || v === '?') return;
    const deg = Number(v);
    void editor.sendEdit([faceRotationOp(ids, dir, deg)], tr('label.faceRotation', { target: faceTarget(ids, dir), deg }));
  }
</script>

<div class="face-bar">
  <button
    type="button"
    class="small-btn"
    title={ids.length > 0 ? tr('uv.autoSelected') : tr('uv.autoAll')}
    disabled={!editor.canEdit || cubeCount === 0}
    onclick={autoUV}>{tr('uv.auto')}</button
  >
  {#if cubeCount === 0}
    <span class="hint">{tr('uv.noCubes')}</span>
  {:else if ids.length === 0}
    <span class="hint">{tr('uv.selectHint')}</span>
  {:else if !perFace}
    <span class="hint">{tr('uv.boxHint')}</span>
  {:else if values}
    <label class="field">
      <span class="dim">{tr('uv.face')}</span>
      <select value={dir} onchange={(e) => setDir(e.currentTarget.value)}>
        <option value="all">{tr('uv.faceAll')}</option>
        {#each DIRS as d (d)}
          <option value={d}>{d}</option>
        {/each}
      </select>
    </label>
    <label class="field">
      <span class="dim">{tr('uv.texture')}</span>
      <select value={values.texture ?? '?'} disabled={!editor.canEdit} onchange={(e) => setTexture(e.currentTarget.value)}>
        {#if values.texture === null}
          <option value="?" disabled>{tr('uv.mixed')}</option>
        {/if}
        <option value="">{tr('uv.textureNone')}</option>
        {#each doc?.textures ?? [] as x (x.id)}
          <option value={x.id}>{x.id} {x.name}</option>
        {/each}
      </select>
    </label>
    <label class="field">
      <span class="dim">{tr('uv.rotation')}</span>
      <select
        value={values.rotation === null ? '?' : String(values.rotation)}
        disabled={!editor.canEdit}
        onchange={(e) => setRotation(e.currentTarget.value)}
      >
        {#if values.rotation === null}
          <option value="?" disabled>{tr('uv.mixed')}</option>
        {/if}
        {#each ROTATIONS as r (r)}
          <option value={String(r)}>{r}°</option>
        {/each}
      </select>
    </label>
    <span class="hint">{tr('uv.faceHint')}</span>
  {/if}
</div>

<style>
  .face-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-height: 30px;
    padding: 4px 6px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-panel);
  }
  .small-btn {
    padding: 1px 8px;
    font-size: 12px;
  }
  .field {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 12px;
  }
  .field select {
    max-width: 120px;
    font-size: 12px;
  }
  .hint {
    font-size: var(--fs-sm);
    color: var(--text-dim);
  }
</style>
