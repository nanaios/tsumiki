<script lang="ts">
  // The top bar: model ID, the menu (save, export JSON, ...), the mode switch
  // (edit | paint), the tools of the mode, adding parts (edit mode), the
  // display mode, and undo / redo with the labels of the steps as tooltips.
  // Tools that change the model are disabled while Claude holds the lock.
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import { isMac, keyLabel } from '../lib/shortcuts';
  import type { DisplayMode, EditTool, Mode, PaintTool } from '../lib/types';
  import { useActions } from './actions';
  import Icon, { type IconName } from './Icon.svelte';
  import Menu, { type MenuEntry } from './Menu.svelte';
  import { listHref, ui } from './ui.svelte';

  const actions = useActions();
  const mac = isMac();

  const MODES: Mode[] = ['edit', 'paint'];
  const EDIT_TOOLS: { tool: EditTool; icon: IconName; key: string }[] = [
    { tool: 'move', icon: 'move', key: 'V' },
    { tool: 'resize', icon: 'resize', key: 'S' },
    { tool: 'rotate', icon: 'rotate', key: 'R' },
    { tool: 'pivot', icon: 'pivot', key: 'P' },
  ];
  const PAINT_TOOLS: { tool: PaintTool; icon: IconName; key: string }[] = [
    { tool: 'pen', icon: 'pen', key: 'B' },
    { tool: 'eraser', icon: 'eraser', key: 'E' },
    { tool: 'line', icon: 'line', key: 'U' },
    { tool: 'rect', icon: 'rect', key: 'U' },
    { tool: 'fill', icon: 'fill', key: 'F' },
    { tool: 'picker', icon: 'picker', key: 'K' },
  ];
  const DISPLAYS: { mode: DisplayMode; icon: IconName }[] = [
    { mode: 'textured', icon: 'textured' },
    { mode: 'solid', icon: 'solid' },
    { mode: 'wireframe', icon: 'wire' },
  ];

  const withKey = (name: string, key: string) => t('toolbar.withKey', { name, key: keyLabel(key, mac) });

  const can = $derived(editor.canEdit);
  const undoTitle = $derived(
    withKey(editor.history.undo_label ? t('toolbar.undoWith', { label: editor.history.undo_label }) : t('toolbar.undo'), 'Ctrl+Z'),
  );
  const redoTitle = $derived(
    withKey(editor.history.redo_label ? t('toolbar.redoWith', { label: editor.history.redo_label }) : t('toolbar.redo'), 'Ctrl+Y'),
  );

  let menuButton = $state<HTMLButtonElement>();
  let menu = $state<{ x: number; y: number; items: MenuEntry[] } | null>(null);

  function toggleMenu(): void {
    if (menu || !menuButton) {
      menu = null;
      return;
    }
    const r = menuButton.getBoundingClientRect();
    const doc = editor.doc;
    const entity = doc?.kind === 'entity';
    menu = {
      x: r.left,
      y: r.bottom + 2,
      items: [
        { label: t('menu.save'), icon: 'save', keys: keyLabel('Ctrl+S', mac), disabled: !doc, run: () => void actions.save() },
        {
          label: t('menu.export'),
          icon: 'export',
          disabled: !doc || entity,
          title: entity ? t('menu.exportEntity') : t('menu.exportHint'),
          run: () => void actions.exportJSON(),
        },
        { separator: true },
        {
          label: t('menu.sidebars'),
          icon: 'sidebar',
          keys: keyLabel('Ctrl+B', mac),
          run: () => (editor.sidebars = !editor.sidebars),
        },
        { label: t('menu.shortcuts'), icon: 'keyboard', run: () => (ui.dialog = 'shortcuts') },
        { separator: true },
        { label: t('menu.list'), icon: 'list', run: () => location.assign(listHref()) },
      ],
    };
  }

  function toggleIsolate(): void {
    if (editor.isolated) editor.isolated = null;
    else if (editor.selection.length > 0) editor.isolated = [...editor.selection];
    else editor.notify(t('isolate.hint'));
  }
</script>

<header class="topbar">
  <a class="icon-btn home" href={listHref()} aria-label={t('app.backToList')} title={t('app.backToList')}><Icon name="back" /></a>
  <span class="model-id mono" title={t('toolbar.modelId')}>{editor.modelId}</span>

  <button
    type="button"
    class="menu-button"
    bind:this={menuButton}
    aria-haspopup="menu"
    aria-expanded={menu !== null}
    onclick={toggleMenu}
  >
    <Icon name="menu" />
    <span>{t('menu.open')}</span>
  </button>

  <span class="divider" aria-hidden="true"></span>

  <div class="seg" role="group" aria-label={t('mode.label')}>
    {#each MODES as m (m)}
      <button type="button" aria-pressed={editor.mode === m} onclick={() => editor.setMode(m)}>{t(`mode.${m}`)}</button>
    {/each}
  </div>

  <div class="group" role="group" aria-label={t('toolbar.tools')}>
    {#if editor.mode === 'edit'}
      {#each EDIT_TOOLS as x (x.tool)}
        <button
          type="button"
          class="icon-btn"
          aria-label={t(`tool.${x.tool}`)}
          title={withKey(t(`tool.${x.tool}`), x.key)}
          aria-pressed={editor.editTool === x.tool}
          disabled={!can}
          onclick={() => (editor.editTool = x.tool)}><Icon name={x.icon} /></button
        >
      {/each}
    {:else}
      {#each PAINT_TOOLS as x (x.tool)}
        <button
          type="button"
          class="icon-btn"
          aria-label={t(`tool.${x.tool}`)}
          title={x.tool === 'picker'
            ? `${withKey(t('tool.picker'), x.key)}\n${t('tool.pickerNote')}`
            : withKey(t(`tool.${x.tool}`), x.key)}
          aria-pressed={editor.paintTool === x.tool}
          disabled={!can}
          onclick={() => (editor.paintTool = x.tool)}><Icon name={x.icon} /></button
        >
      {/each}
    {/if}
  </div>

  {#if editor.mode === 'edit'}
    <span class="divider" aria-hidden="true"></span>
    <button type="button" class="add" title={t('toolbar.addCube')} disabled={!can} onclick={() => void actions.addCube()}>
      <Icon name="cube" />
      <span>{t('toolbar.addCube')}</span>
    </button>
    <button
      type="button"
      class="add"
      title={withKey(t('toolbar.addGroup'), 'Ctrl+G')}
      disabled={!can}
      onclick={() => void actions.addGroup()}
    >
      <Icon name="folder" />
      <span>{t('ctx.addGroup')}</span>
    </button>
  {/if}

  <span class="grow"></span>

  <div class="group" role="group" aria-label={t('toolbar.display')}>
    {#each DISPLAYS as d (d.mode)}
      <button
        type="button"
        class="icon-btn"
        aria-label={t(`display.${d.mode}`)}
        title={withKey(t(`display.${d.mode}`), 'Z')}
        aria-pressed={editor.display === d.mode}
        onclick={() => (editor.display = d.mode)}><Icon name={d.icon} /></button
      >
    {/each}
    <button
      type="button"
      class="icon-btn"
      aria-label={t('toolbar.grid')}
      title={withKey(t('toolbar.grid'), 'G')}
      aria-pressed={editor.showGrid}
      onclick={() => (editor.showGrid = !editor.showGrid)}><Icon name="grid" /></button
    >
    <button
      type="button"
      class="icon-btn"
      aria-label={t('toolbar.isolate')}
      title={withKey(t('toolbar.isolate'), 'I')}
      aria-pressed={editor.isolated !== null}
      onclick={toggleIsolate}><Icon name="isolate" /></button
    >
  </div>

  <span class="divider" aria-hidden="true"></span>

  <div class="group" role="group" aria-label={`${t('toolbar.undo')} / ${t('toolbar.redo')}`}>
    <button
      type="button"
      class="icon-btn"
      aria-label={undoTitle}
      title={undoTitle}
      disabled={!can || !editor.history.can_undo}
      onclick={() => void actions.undo()}><Icon name="undo" /></button
    >
    <button
      type="button"
      class="icon-btn"
      aria-label={redoTitle}
      title={redoTitle}
      disabled={!can || !editor.history.can_redo}
      onclick={() => void actions.redo()}><Icon name="redo" /></button
    >
  </div>
</header>

{#if menu}
  <Menu items={menu.items} x={menu.x} y={menu.y} label={t('menu.open')} anchor={menuButton} onclose={() => (menu = null)} />
{/if}

<style>
  .topbar {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
    height: 40px;
    padding: 0 8px;
    background: var(--bg-panel);
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
  }
  .home {
    color: var(--text-dim);
  }
  .model-id {
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 12px;
    font-weight: 600;
  }
  .menu-button,
  .add {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 28px;
  }
  .divider {
    flex: none;
    width: 1px;
    height: 20px;
    margin: 0 2px;
    background: var(--border);
  }
  .seg {
    display: inline-flex;
    flex: none;
  }
  .seg button {
    height: 28px;
    padding: 0 12px;
    border-radius: 0;
  }
  .seg button:first-child {
    border-radius: var(--radius) 0 0 var(--radius);
  }
  .seg button:last-child {
    border-radius: 0 var(--radius) var(--radius) 0;
    margin-left: -1px;
  }
  .seg button[aria-pressed='true'] {
    position: relative;
    background: var(--accent-2);
    border-color: var(--accent);
  }
  .group {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: 1px;
  }
  .grow {
    flex: 1;
    min-width: 8px;
  }
</style>
