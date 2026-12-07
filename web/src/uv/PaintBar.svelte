<script lang="ts">
  // The paint-mode bar of the UV panel: the paint tools and their options
  // (brush size, filled rectangles), the primary and secondary colors (a
  // color input and an opacity slider each), and the named palette of the
  // texture (click: primary color, right-click: secondary; "+" adds the
  // primary color under a name). Takes no props.
  import Icon, { type IconName } from '../components/Icon.svelte';
  import { editor } from '../lib/editor.svelte';
  import { MAX_BRUSH } from '../lib/paint';
  import type { PaintTool } from '../lib/types';
  import { uvState } from './state.svelte';
  import { tr, type StrKey } from './strings';
  import { cssColor, joinColor, paletteSetOp, sameColor, splitColor, suggestPaletteName, validPaletteName } from './textureops';

  const TOOLS: { tool: PaintTool; icon: IconName; title: StrKey }[] = [
    { tool: 'pen', icon: 'pen', title: 'tool.pen' },
    { tool: 'eraser', icon: 'eraser', title: 'tool.eraser' },
    { tool: 'line', icon: 'line', title: 'tool.line' },
    { tool: 'rect', icon: 'rect', title: 'tool.rect' },
    { tool: 'fill', icon: 'fill', title: 'tool.fill' },
    { tool: 'gradient', icon: 'gradient', title: 'tool.gradient' },
    { tool: 'picker', icon: 'picker', title: 'tool.picker' },
  ];

  const uid = $props.id();
  const texId = $derived(editor.currentTexture);
  const meta = $derived(editor.doc?.textures.find((x) => x.id === texId) ?? null);
  const primary = $derived(splitColor(editor.color));
  const secondary = $derived(splitColor(editor.color2));

  /** The "+" form of the palette: the name being typed, or null when closed. */
  let adding = $state<string | null>(null);
  let nameInput = $state<HTMLInputElement>();

  function setColor(which: 1 | 2, hex: string, alpha: number): void {
    const c = joinColor(hex, alpha);
    if (which === 1) editor.color = c;
    else editor.color2 = c;
  }

  function swap(): void {
    const c = editor.color;
    editor.color = editor.color2;
    editor.color2 = c;
  }

  function setBrush(v: number): void {
    if (Number.isFinite(v)) editor.brushSize = Math.min(MAX_BRUSH, Math.max(1, Math.round(v)));
  }

  function openAdd(): void {
    adding = suggestPaletteName(meta?.palette ?? []);
    queueMicrotask(() => nameInput?.select());
  }

  async function add(): Promise<void> {
    const name = (adding ?? '').trim();
    if (!meta || !validPaletteName(name)) {
      editor.notify(tr('palette.nameInvalid'), 'error');
      return;
    }
    adding = null;
    await editor.sendTexture(meta.id, [paletteSetOp(name, editor.color)], tr('label.paletteAdd', { name, tex: meta.id }));
  }

  function onNameKey(e: KeyboardEvent): void {
    if (e.isComposing) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      void add();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      adding = null;
    }
  }
</script>

<div class="paint-bar">
  <div class="row">
    <div class="tools" role="group" aria-label={tr('tool.group')}>
      {#each TOOLS as x (x.tool)}
        <button
          type="button"
          class="icon-btn small"
          aria-label={tr(x.title)}
          title={tr(x.title)}
          aria-pressed={editor.paintTool === x.tool}
          disabled={!editor.canEdit && x.tool !== 'picker'}
          onclick={() => (editor.paintTool = x.tool)}><Icon name={x.icon} size={14} /></button
        >
      {/each}
    </div>
    {#if editor.paintTool === 'pen' || editor.paintTool === 'eraser'}
      <label class="brush" title={tr('tool.brushSize')}>
        <span class="sr-only">{tr('tool.brushSize')}</span>
        <span class="dim" aria-hidden="true"><Icon name="brush" size={14} /></span>
        <input
          type="number"
          min="1"
          max={MAX_BRUSH}
          step="1"
          value={editor.brushSize}
          onchange={(e) => setBrush(e.currentTarget.valueAsNumber)}
        />
      </label>
    {:else if editor.paintTool === 'rect'}
      <label class="check" title={tr('tool.fillShapes')}>
        <input type="checkbox" bind:checked={uvState.fillShapes} />
        <span>{tr('tool.fillShapes')}</span>
      </label>
    {/if}
  </div>

  <div class="row">
    <div class="colors">
      <label class="swatch" title={tr('color.primary')}>
        <span class="sr-only">{tr('color.primary')}</span>
        <span class="chip big" style:--c={cssColor(editor.color)}></span>
        <input type="color" value={primary.hex} oninput={(e) => setColor(1, e.currentTarget.value, primary.alpha)} />
      </label>
      <input
        class="alpha"
        type="range"
        min="0"
        max="255"
        value={primary.alpha}
        aria-label="{tr('color.primary')}: {tr('color.opacity')}"
        title="{tr('color.opacity')} {Math.round((primary.alpha / 255) * 100)}%"
        oninput={(e) => setColor(1, primary.hex, e.currentTarget.valueAsNumber)}
      />
      <button type="button" class="icon-btn small" title={tr('color.swap')} aria-label={tr('color.swap')} onclick={swap}
        ><Icon name="swap" size={14} /></button
      >
      <label class="swatch" title={tr('color.secondary')}>
        <span class="sr-only">{tr('color.secondary')}</span>
        <span class="chip big" style:--c={cssColor(editor.color2)}></span>
        <input type="color" value={secondary.hex} oninput={(e) => setColor(2, e.currentTarget.value, secondary.alpha)} />
      </label>
      <input
        class="alpha"
        type="range"
        min="0"
        max="255"
        value={secondary.alpha}
        aria-label="{tr('color.secondary')}: {tr('color.opacity')}"
        title="{tr('color.opacity')} {Math.round((secondary.alpha / 255) * 100)}%"
        oninput={(e) => setColor(2, secondary.hex, e.currentTarget.valueAsNumber)}
      />
    </div>
  </div>

  {#if meta}
    <div class="row palette" role="group" aria-label={tr('palette.title')}>
      <span class="dim small">{tr('palette.title')}</span>
      {#each meta.palette as p (p.name)}
        <button
          type="button"
          class="chip pal"
          class:current={sameColor(p.color, editor.color)}
          style:--c={cssColor(p.color)}
          title={tr('palette.chip', { name: p.name, color: p.color })}
          aria-label={tr('palette.chip', { name: p.name, color: p.color })}
          onclick={() => (editor.color = p.color)}
          oncontextmenu={(e) => {
            e.preventDefault();
            editor.color2 = p.color;
          }}
        ></button>
      {/each}
      {#if adding !== null}
        <input
          id="{uid}-name"
          class="name"
          bind:this={nameInput}
          bind:value={adding}
          placeholder={tr('palette.namePlaceholder')}
          aria-label={tr('palette.namePlaceholder')}
          maxlength="32"
          spellcheck="false"
          autocomplete="off"
          onkeydown={onNameKey}
        />
        <button type="button" class="small-btn" disabled={!editor.canEdit} onclick={() => void add()}>{tr('common.add')}</button>
        <button type="button" class="icon-btn small" aria-label={tr('common.cancel')} title={tr('common.cancel')} onclick={() => (adding = null)}
          ><Icon name="close" size={12} /></button
        >
      {:else}
        <button
          type="button"
          class="icon-btn small"
          title={tr('palette.add')}
          aria-label={tr('palette.add')}
          disabled={!editor.canEdit}
          onclick={openAdd}><Icon name="plus" size={14} /></button
        >
      {/if}
    </div>
  {/if}
</div>

<style>
  .paint-bar {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 4px 6px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-panel);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-height: 24px;
  }
  .tools,
  .colors {
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }
  .colors {
    gap: 4px;
  }
  .brush {
    display: inline-flex;
    align-items: center;
    gap: var(--sp-1);
  }
  .brush input {
    width: 52px;
  }
  .check {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 12px;
  }
  .swatch {
    position: relative;
    display: inline-flex;
    cursor: pointer;
  }
  .swatch input[type='color'] {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    padding: 0;
    border: 0;
    opacity: 0;
    cursor: pointer;
  }
  .chip {
    display: inline-block;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 3px;
    /* the color over a checkerboard, so that transparency shows */
    background:
      linear-gradient(var(--c), var(--c)),
      repeating-conic-gradient(#555 0% 25%, #333 0% 50%) 0 0 / 8px 8px;
  }
  .chip.big {
    width: 24px;
    height: 22px;
  }
  .swatch:focus-within .chip {
    outline: 2px solid var(--accent);
  }
  .alpha {
    width: 56px;
  }
  .palette {
    gap: 3px;
  }
  .pal {
    cursor: pointer;
  }
  .pal:hover {
    border-color: var(--accent);
  }
  .pal.current {
    border-color: var(--text);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .small {
    font-size: var(--fs-sm);
    margin-right: 2px;
  }
  .name {
    width: 96px;
    font-family: var(--mono);
    font-size: 12px;
  }
  .small-btn {
    padding: 1px 8px;
    font-size: 12px;
  }
</style>
