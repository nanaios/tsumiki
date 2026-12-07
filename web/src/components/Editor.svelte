<script lang="ts">
  // The editor page (/?model=<id>): top bar, lock band, outliner | 3D view |
  // properties over the UV panel (the display panel in the display tab),
  // status bar; toasts, the force-unlock
  // dialog, the shortcut list, and an overlay while the connection is down.
  // Creates the part commands (actions.ts) for the children and installs the
  // keyboard shortcuts.
  import { onMount } from 'svelte';
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { ancestorsOf } from '../lib/ops';
  import { installShortcuts, isMac, toolMemory } from '../lib/shortcuts';
  import UVPanel from '../uv/UVPanel.svelte';
  import Viewport from '../viewport/Viewport.svelte';
  import { createActions, provideActions } from './actions';
  import DisplayPanel from './DisplayPanel.svelte';
  import ForceDialog from './ForceDialog.svelte';
  import LockBand from './LockBand.svelte';
  import Outliner from './Outliner.svelte';
  import Properties from './Properties.svelte';
  import ShortcutsDialog from './ShortcutsDialog.svelte';
  import Splitter from './Splitter.svelte';
  import StatusBar from './StatusBar.svelte';
  import Toasts from './Toasts.svelte';
  import TopBar from './TopBar.svelte';
  import { fitPanels, LAYOUT_LIMITS, modeKeys } from './layout';
  import { listHref, ui } from './ui.svelte';

  let { modelId }: { modelId: string } = $props();

  const actions = createActions(editor, {
    startRename(id: string): void {
      // F2 with a hidden outliner or a collapsed group: show the row first.
      editor.sidebars = true;
      if (!ui.layout.showLeft) ui.setLayout({ showLeft: true });
      const doc = editor.doc;
      if (doc) ui.setCollapsed(ancestorsOf(doc, id), false);
      ui.renaming = id;
    },
  });
  provideActions(actions);

  // Space swaps to the previous tool: note every tool change (buttons and keys alike).
  $effect(() => {
    toolMemory.note('edit', editor.editTool);
  });
  $effect(() => {
    toolMemory.note('paint', editor.paintTool);
  });

  onMount(() => {
    editor.connect(modelId);
    const uninstall = installShortcuts({
      editor,
      actions,
      tools: toolMemory,
      mac: isMac(),
      blocked: () => ui.busy || editor.forceDialog || editor.status !== 'open' || editor.doc === null,
      hasTextSelection: () => {
        const s = window.getSelection();
        return s !== null && !s.isCollapsed && s.toString().trim() !== '';
      },
      isolateHint: t('isolate.hint'),
    });
    return () => {
      uninstall();
      editor.disconnect();
    };
  });

  /** Width of the row with the panels, and height of the right column (to turn pointer pixels into the split). */
  let mainWidth = $state(0);
  let rightHeight = $state(0);

  // Each side panel can be hidden on its own; Ctrl+B (editor.sidebars) hides both.
  const showLeft = $derived(editor.sidebars && ui.layout.showLeft);
  const showRight = $derived(editor.sidebars && ui.layout.showRight);
  // The right column keeps its own width and split per mode (painting wants a large UV panel).
  const keys = $derived(modeKeys(editor.mode));
  const split = $derived(ui.layout[keys.split]);
  // Squeezed in a narrow window so that the 3D view keeps its share. Before
  // the first measure the row is as wide as the window, so that the first
  // layout (and the camera framed on it) is already the right one.
  const widths = $derived(
    fitPanels(mainWidth > 0 ? mainWidth : window.innerWidth, showLeft ? ui.layout.left : null, showRight ? ui.layout[keys.right] : null),
  );

  // "Connecting" only for the first connection; a dropped one keeps saying "reconnecting" between attempts.
  const overlay = $derived(
    editor.status === 'open'
      ? editor.doc === null
        ? t('status.loading')
        : ''
      : editor.status === 'connecting' && editor.doc === null
        ? t('status.connecting')
        : t('status.disconnected'),
  );
</script>

<svelte:head>
  <title>{modelId} · {t('app.title')}</title>
</svelte:head>

{#if editor.notFound}
  <main class="not-found">
    <h1>{t('notFound.title')}</h1>
    <p>{t('notFound.body', { id: modelId })}</p>
    <p><a href={listHref()}>{t('notFound.back')}</a></p>
    <p class="dim small">{t('app.unofficial')}</p>
  </main>
{:else}
  <div class="editor">
    <TopBar />
    <LockBand />
    <div class="main" bind:clientWidth={mainWidth}>
      {#if showLeft}
        <aside class="left" style:width="{widths.left}px">
          <Outliner />
        </aside>
        <Splitter
          orientation="vertical"
          label={t('layout.resizeLeft')}
          value={widths.left}
          min={Math.min(widths.left, LAYOUT_LIMITS.left[0])}
          max={LAYOUT_LIMITS.left[1]}
          perPixel={1}
          step={16}
          onchange={(v) => ui.setLayout({ left: v })}
        />
      {/if}
      <div class="center">
        <Viewport />
      </div>
      {#if showRight}
        <Splitter
          orientation="vertical"
          label={t('layout.resizeRight')}
          value={widths.right}
          min={Math.min(widths.right, LAYOUT_LIMITS[keys.right][0])}
          max={LAYOUT_LIMITS[keys.right][1]}
          perPixel={-1}
          step={16}
          onchange={(v) => ui.setSize(keys.right, v)}
        />
        <aside
          class="right"
          style:width="{widths.right}px"
          style:grid-template-rows={editor.mode === 'display' ? 'minmax(0, 1fr)' : `minmax(0, ${split}fr) auto minmax(0, ${1 - split}fr)`}
          bind:clientHeight={rightHeight}
        >
          {#if editor.mode === 'display'}
            <div class="pane">
              <DisplayPanel />
            </div>
          {:else}
            <div class="pane">
              <Properties />
            </div>
            <Splitter
              orientation="horizontal"
              label={t('layout.resizeSplit')}
              value={split}
              min={LAYOUT_LIMITS[keys.split][0]}
              max={LAYOUT_LIMITS[keys.split][1]}
              perPixel={1 / Math.max(1, rightHeight)}
              step={0.03}
              onchange={(v) => ui.setSize(keys.split, v)}
            />
            <div class="pane">
              <UVPanel />
            </div>
          {/if}
        </aside>
      {/if}
      {#if overlay}
        <div class="overlay" role="status">
          <div class="card">
            <span class="spinner" aria-hidden="true"></span>
            <span>{overlay}</span>
          </div>
        </div>
      {/if}
    </div>
    <StatusBar />
    <Toasts />
  </div>

  {#if editor.forceDialog}
    <ForceDialog />
  {/if}
  {#if ui.dialog === 'shortcuts'}
    <ShortcutsDialog />
  {/if}
{/if}

<style>
  .editor {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
  }
  .main {
    position: relative;
    display: flex;
    flex: 1;
    min-height: 0;
  }
  .left,
  .right {
    flex: none;
    min-height: 0;
    overflow: hidden;
  }
  .right {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    background: var(--bg-panel);
  }
  .pane {
    position: relative;
    min-height: 0;
    overflow: hidden;
  }
  .center {
    position: relative;
    flex: 1 1 0;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
    background: var(--bg);
  }
  .overlay {
    position: absolute;
    inset: 0;
    z-index: 30;
    display: flex;
    align-items: center;
    justify-content: center;
    background: rgba(20, 21, 25, 0.6);
  }
  .card {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 12px 18px;
    background: var(--bg-panel-2);
    border: 1px solid var(--border);
    border-radius: 6px;
    box-shadow: var(--shadow);
  }
  .spinner {
    width: 14px;
    height: 14px;
    border: 2px solid var(--border);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .spinner {
      animation: none;
    }
  }
  .not-found {
    max-width: 560px;
    margin: 0 auto;
    padding: 72px 24px;
    line-height: 1.6;
  }
  .not-found h1 {
    margin: 0 0 12px;
    font-size: var(--fs-xl);
  }
  .small {
    margin-top: 40px;
    font-size: var(--fs-sm);
  }
</style>
