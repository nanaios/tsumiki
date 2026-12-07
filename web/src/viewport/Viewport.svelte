<script lang="ts">
  // The three.js 3D view. Takes no props: it fills its parent, reads the
  // `editor` state and drives it (selection, gizmo edits, painting). The
  // engine is in controller.ts; this component creates it, feeds it the
  // reactive state and shows the messages for a missing or lost WebGL.
  import { onMount } from 'svelte';
  import { editor } from '../lib/editor.svelte';
  import { ViewportController } from './controller';
  import { tr } from './strings';

  let host: HTMLDivElement;
  let canvas: HTMLCanvasElement;
  let controller = $state<ViewportController | null>(null);
  let failed = $state(false);
  let lost = $state(false);

  onMount(() => {
    try {
      const c = new ViewportController(host, canvas, { contextLost: (v) => (lost = v) });
      controller = c;
      return () => {
        controller = null;
        c.dispose();
      };
    } catch (err) {
      console.error('3D view:', err);
      failed = true;
      return undefined;
    }
  });

  // The model, the display state, the selection and the tools.
  $effect(() => {
    const c = controller;
    if (!c) return;
    void editor.doc;
    void editor.display;
    void editor.selection;
    void editor.isolated;
    void editor.mode;
    void editor.displaySlot;
    void editor.editTool;
    void editor.paintTool;
    void editor.showGrid;
    void editor.lock;
    void editor.status;
    c.refresh();
  });

  // Texture pixels (painting, patches from the server).
  $effect(() => {
    const c = controller;
    if (!c) return;
    void editor.texVersion;
    c.refreshTextures();
  });

  // Claude's highlights start fading.
  $effect(() => {
    const c = controller;
    if (!c) return;
    void editor.highlights;
    c.requestRender();
  });
</script>

<div class="viewport" bind:this={host}>
  <canvas bind:this={canvas} class:hidden={failed}></canvas>
  {#if failed}
    <p class="message">{tr('noWebGL')}</p>
  {:else if lost}
    <p class="message">{tr('contextLost')}</p>
  {/if}
</div>

<style>
  .viewport {
    position: absolute;
    inset: 0;
    overflow: hidden;
    background: #25262c;
  }
  canvas {
    display: block;
    width: 100%;
    height: 100%;
    outline: none;
    touch-action: none;
  }
  canvas.hidden {
    display: none;
  }
  .message {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    margin: 0;
    padding: 24px;
    text-align: center;
    color: var(--text-dim, #a0a4b0);
    background: rgba(20, 21, 26, 0.8);
  }
</style>
