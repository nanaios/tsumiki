<script lang="ts">
  // The outliner: the part tree of the model. Groups are open by default
  // (collapsing is local to this page, ui.collapsed). Rows show the kind, the
  // name, the short ID and an eye that shows / hides the part; parts Claude
  // changed a moment ago are tinted. Click selects (Ctrl/Cmd toggles, Shift
  // selects a range), double click or F2 renames in place, drag and drop
  // moves parts (reparent / reorder), right click opens the part menu. The
  // rows are a WAI-ARIA tree: arrow keys move, Space/Enter select.
  import { onDestroy, tick, untrack } from 'svelte';
  import { editor } from '../lib/editor.svelte';
  import { t } from '../lib/i18n';
  import {
    ancestorsOf,
    dropPlacement,
    dropPositionAt,
    hiddenParts,
    rangeBetween,
    topLevel,
    treeKey,
    visibleRows,
    type DropPosition,
    type OutlineRow,
    type Placement,
  } from '../lib/ops';
  import { isMac, keyLabel } from '../lib/shortcuts';
  import { useActions } from './actions';
  import Icon from './Icon.svelte';
  import Menu, { type MenuEntry } from './Menu.svelte';
  import { ui } from './ui.svelte';

  const actions = useActions();
  const mac = isMac();

  const doc = $derived(editor.doc);
  const rows = $derived(doc ? visibleRows(doc, ui.collapsed) : []);
  const order = $derived(rows.map((r) => r.id));
  const selected = $derived(new Set(editor.selection));
  const hidden = $derived(doc ? hiddenParts(doc) : new Set<string>());
  const groupIds = $derived(doc ? Object.keys(doc.groups) : []);
  const can = $derived(editor.canEdit);

  let tree = $state<HTMLDivElement>();
  /** The row with the keyboard focus (roving tabindex). */
  let focusId = $state<string | null>(null);
  /** The row Tab enters the tree on: the focused row, else the first selected row, else the first row. */
  const tabStop = $derived(
    focusId !== null && order.includes(focusId) ? focusId : (rows.find((r) => selected.has(r.id))?.id ?? rows[0]?.id ?? null),
  );
  /** Where Shift+click and Shift+arrow ranges start. */
  let anchor: string | null = null;

  /** The parts being dragged (top-level ones). */
  let dragIds: string[] = [];
  /** Where a drop would land: the target row (null = after the last row) and the position. */
  let dropAt = $state<{ id: string | null; pos: DropPosition } | null>(null);

  let menu = $state<{ x: number; y: number; items: MenuEntry[] } | null>(null);

  // A single part selected elsewhere (3D view, paste): open its groups and scroll it into view.
  $effect(() => {
    const sel = editor.selection;
    untrack(() => {
      const d = editor.doc;
      if (!d || sel.length !== 1) return;
      const id = sel[0];
      ui.setCollapsed(ancestorsOf(d, id), false);
      void tick().then(() => rowEl(id)?.scrollIntoView({ block: 'nearest' }));
    });
  });

  // Stop renaming when the part is gone or Claude takes the lock.
  $effect(() => {
    const id = ui.renaming;
    if (id === '') return;
    const d = editor.doc;
    if (!d || !editor.canEdit || (d.cubes[id] === undefined && d.groups[id] === undefined)) ui.renaming = '';
  });

  onDestroy(() => {
    ui.renaming = '';
  });

  function rowEl(id: string): HTMLElement | null {
    return tree?.querySelector<HTMLElement>(`[data-id="${CSS.escape(id)}"]`) ?? null;
  }

  function focusRow(id: string): void {
    focusId = id;
    void tick().then(() => rowEl(id)?.focus());
  }

  function partOf(id: string): { name: string; visible: boolean } | undefined {
    return doc?.cubes[id] ?? doc?.groups[id];
  }

  // ---- selection -------------------------------------------------------------

  function onRowClick(e: MouseEvent, id: string): void {
    if (ui.renaming === id) return;
    const toggle = e.ctrlKey || e.metaKey;
    if (e.shiftKey && anchor !== null && order.includes(anchor)) {
      editor.select(rangeBetween(order, anchor, id), toggle ? 'add' : 'set');
    } else {
      editor.select([id], toggle ? 'toggle' : 'set');
      anchor = id;
    }
    focusId = id;
  }

  function onRowKey(e: KeyboardEvent, row: OutlineRow): void {
    // Keys typed into the rename field or pressed on a button inside the row.
    if (e.target !== e.currentTarget || e.altKey || !doc) return;
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault();
      // Space would also swap the tool (global shortcut): here it selects.
      e.stopPropagation();
      editor.select([row.id], e.ctrlKey || e.metaKey ? 'toggle' : 'set');
      anchor = row.id;
      return;
    }
    const act = treeKey(doc, rows, row.id, e.key);
    if (!act) return;
    e.preventDefault();
    if (act.type === 'expand') ui.setCollapsed([act.id], false);
    else if (act.type === 'collapse') ui.setCollapsed([act.id], true);
    else {
      if (e.shiftKey) editor.select(rangeBetween(order, anchor ?? row.id, act.id));
      else if (!(e.ctrlKey || e.metaKey)) {
        editor.select([act.id]);
        anchor = act.id;
      }
      focusRow(act.id);
    }
  }

  // ---- rename ----------------------------------------------------------------

  function startEdit(input: HTMLInputElement): void {
    input.scrollIntoView({ block: 'nearest' });
    input.focus();
    input.select();
  }

  function finishRename(id: string, value: string): void {
    if (ui.renaming !== id) return;
    ui.renaming = '';
    void actions.renameTo(id, value.trim());
  }

  function onRenameKey(e: KeyboardEvent & { currentTarget: HTMLInputElement }, id: string): void {
    e.stopPropagation();
    // Enter also confirms the IME conversion (Japanese input): not a commit.
    if (e.isComposing) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      finishRename(id, e.currentTarget.value);
      focusRow(id);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      ui.renaming = '';
      focusRow(id);
    }
  }

  // ---- buttons in the rows ---------------------------------------------------

  function toggleOpen(e: MouseEvent, row: OutlineRow): void {
    e.stopPropagation();
    ui.setCollapsed([row.id], row.open);
  }

  function toggleVisible(e: MouseEvent, id: string): void {
    e.stopPropagation();
    const part = partOf(id);
    if (part) void actions.setVisible([id], !part.visible);
  }

  // ---- context menu ----------------------------------------------------------

  function openMenu(e: MouseEvent, id: string | null): void {
    e.preventDefault();
    if (!doc) return;
    if (id !== null) {
      if (!selected.has(id)) {
        editor.select([id]);
        anchor = id;
      }
      focusId = id;
    } else {
      editor.select([]);
    }
    let x = e.clientX;
    let y = e.clientY;
    if (x === 0 && y === 0 && id !== null) {
      // Opened with the keyboard (context menu key, Shift+F10).
      const r = rowEl(id)?.getBoundingClientRect();
      if (r) {
        x = r.left + 24;
        y = r.bottom;
      }
    }
    const k = (combo: string) => keyLabel(combo, mac);
    const paste: MenuEntry = {
      label: t('ctx.paste'),
      icon: 'paste',
      keys: k('Ctrl+V'),
      disabled: !can || !actions.canPaste(),
      run: () => void actions.paste(),
    };
    const items: MenuEntry[] = [
      { label: t('ctx.addCube'), icon: 'cube', disabled: !can, run: () => void actions.addCube(id) },
      { label: t('ctx.addGroup'), icon: 'folder', disabled: !can, run: () => void actions.addGroupAt(id) },
      { separator: true },
    ];
    if (id === null) {
      items.push(paste);
    } else {
      items.push(
        { label: t('ctx.copy'), icon: 'copy', keys: k('Ctrl+C'), run: () => actions.copy() },
        { label: t('ctx.cut'), icon: 'cut', keys: k('Ctrl+X'), disabled: !can, run: () => void actions.cut() },
        paste,
        { separator: true },
        { label: t('ctx.duplicate'), icon: 'plus', keys: k('Ctrl+D'), disabled: !can, run: () => void actions.duplicate() },
        { label: t('ctx.rename'), icon: 'rename', keys: 'F2', disabled: !can, run: () => actions.rename(id) },
        { label: t('ctx.mirrorCopy'), icon: 'mirror', disabled: !can, run: () => void actions.mirrorCopy() },
        { separator: true },
        { label: t('ctx.delete'), icon: 'trash', keys: k('Delete'), danger: true, disabled: !can, run: () => void actions.remove() },
      );
    }
    menu = { x, y, items };
  }

  // ---- drag and drop ---------------------------------------------------------

  function onDragStart(e: DragEvent, id: string): void {
    if (!doc || !can || ui.renaming !== '') {
      e.preventDefault();
      return;
    }
    dragIds = selected.has(id) ? topLevel(doc, editor.selection) : [id];
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', dragIds.join(' '));
    }
  }

  /** Where the dragged parts land for the pointer over a row (null = the empty area below the rows). */
  function landing(e: DragEvent, row: OutlineRow | null): { place: Required<Placement>; pos: DropPosition } | null {
    if (!doc || dragIds.length === 0) return null;
    if (row === null) {
      const place = dropPlacement(doc, dragIds, null, 'after');
      return place ? { place, pos: 'after' } : null;
    }
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const pos = dropPositionAt((e.clientY - r.top) / Math.max(1, r.height), row.group, row.open && row.hasChildren);
    const place = dropPlacement(doc, dragIds, row.id, pos);
    return place ? { place, pos } : null;
  }

  function onDragOver(e: DragEvent, row: OutlineRow | null): void {
    const l = landing(e, row);
    if (!l) {
      dropAt = null;
      return; // not calling preventDefault: dropping is not allowed here
    }
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
    dropAt = { id: row?.id ?? null, pos: l.pos };
  }

  function onDragLeave(e: DragEvent, id: string | null): void {
    const into = e.relatedTarget as Node | null;
    if (into && (e.currentTarget as HTMLElement).contains(into)) return;
    if (dropAt?.id === id) dropAt = null;
  }

  function onDrop(e: DragEvent, row: OutlineRow | null): void {
    e.preventDefault();
    const l = landing(e, row);
    const ids = dragIds;
    endDrag();
    if (l) void actions.moveTo(ids, l.place);
  }

  function endDrag(): void {
    dragIds = [];
    dropAt = null;
  }
</script>

<div class="outliner">
  <div class="panel-head">
    <span>{t('outliner.title')}</span>
    <span class="grow"></span>
    <button
      type="button"
      class="icon-btn small"
      aria-label={t('outliner.expandAll')}
      title={t('outliner.expandAll')}
      disabled={groupIds.length === 0}
      onclick={() => ui.setCollapsed(groupIds, false)}><Icon name="chevron-down" size={14} /></button
    >
    <button
      type="button"
      class="icon-btn small"
      aria-label={t('outliner.collapseAll')}
      title={t('outliner.collapseAll')}
      disabled={groupIds.length === 0}
      onclick={() => ui.setCollapsed(groupIds, true)}><Icon name="chevron-right" size={14} /></button
    >
  </div>

  <div class="scroll">
    {#if doc && rows.length === 0}
      <div class="empty">
        <p class="empty-title">{t('outliner.empty')}</p>
        <p>{t('outliner.emptyHint')}</p>
        <button type="button" class="icon-text" disabled={!can} onclick={() => void actions.addCube()}>
          <Icon name="cube" size={14} />{t('toolbar.addCube')}
        </button>
      </div>
    {/if}
    <div class="tree" role="tree" aria-label={t('outliner.tree')} aria-multiselectable="true" bind:this={tree}>
      {#each rows as row (row.id)}
        {@const part = partOf(row.id)}
        {@const isSelected = selected.has(row.id)}
        {@const touched = editor.isHighlighted(row.id)}
        {@const visible = part?.visible ?? true}
        <div
          role="treeitem"
          class="row"
          class:selected={isSelected}
          class:touched
          class:off={hidden.has(row.id)}
          class:drop-before={dropAt?.id === row.id && dropAt.pos === 'before'}
          class:drop-after={dropAt?.id === row.id && dropAt.pos === 'after'}
          class:drop-inside={dropAt?.id === row.id && dropAt.pos === 'inside'}
          class:drop-first={dropAt?.id === row.id && dropAt.pos === 'first'}
          data-id={row.id}
          style:--depth={row.depth}
          tabindex={row.id === tabStop ? 0 : -1}
          aria-level={row.depth + 1}
          aria-setsize={row.size}
          aria-posinset={row.pos}
          aria-expanded={row.group && row.hasChildren ? row.open : undefined}
          aria-selected={isSelected}
          draggable={can && ui.renaming === ''}
          onclick={(e) => onRowClick(e, row.id)}
          ondblclick={(e) => {
            if (!(e.target as Element).closest('button, input')) actions.rename(row.id);
          }}
          onkeydown={(e) => onRowKey(e, row)}
          oncontextmenu={(e) => openMenu(e, row.id)}
          ondragstart={(e) => onDragStart(e, row.id)}
          ondragover={(e) => onDragOver(e, row)}
          ondragleave={(e) => onDragLeave(e, row.id)}
          ondrop={(e) => onDrop(e, row)}
          ondragend={endDrag}
        >
          {#if row.group && row.hasChildren}
            <button
              type="button"
              class="twisty"
              tabindex="-1"
              aria-label={t(row.open ? 'outliner.collapse' : 'outliner.expand')}
              onclick={(e) => toggleOpen(e, row)}
            >
              <Icon name={row.open ? 'chevron-down' : 'chevron-right'} size={12} />
            </button>
          {:else}
            <span class="twisty"></span>
          {/if}
          <span class="kind"><Icon name={row.group ? 'folder' : 'cube'} size={14} /></span>
          {#if ui.renaming === row.id}
            <input
              class="rename"
              type="text"
              value={part?.name ?? ''}
              aria-label={t('ctx.rename')}
              autocomplete="off"
              spellcheck="false"
              {@attach startEdit}
              onkeydown={(e) => onRenameKey(e, row.id)}
              onblur={(e) => finishRename(row.id, e.currentTarget.value)}
              onclick={(e) => e.stopPropagation()}
            />
          {:else}
            <span class="name">{part?.name ?? row.id}</span>
          {/if}
          {#if touched}
            <span class="touched-dot" title={t('outliner.touched')}><Icon name="dot" size={10} /></span>
          {/if}
          <span class="id">{row.id}</span>
          <button
            type="button"
            class="eye"
            class:hidden-part={!visible}
            tabindex="-1"
            disabled={!can}
            aria-label={t(visible ? 'outliner.hide' : 'outliner.show')}
            title={t(visible ? 'outliner.hide' : 'outliner.show')}
            onclick={(e) => toggleVisible(e, row.id)}
          >
            <Icon name={visible ? 'eye' : 'eye-off'} size={14} />
          </button>
        </div>
      {/each}
    </div>
    <!-- The empty area below the rows: click to deselect, drop to move to the end, right click for the menu. -->
    <div
      class="tail"
      class:drop-line={dropAt !== null && dropAt.id === null}
      role="presentation"
      onclick={() => editor.select([])}
      oncontextmenu={(e) => openMenu(e, null)}
      ondragover={(e) => onDragOver(e, null)}
      ondragleave={(e) => onDragLeave(e, null)}
      ondrop={(e) => onDrop(e, null)}
    ></div>
  </div>
</div>

{#if menu}
  <Menu items={menu.items} x={menu.x} y={menu.y} label={t('outliner.menu')} onclose={() => (menu = null)} />
{/if}

<style>
  .outliner {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: var(--bg-panel);
  }
  .scroll {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
    overflow: auto;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--sp-2);
    padding: var(--sp-3);
    font-size: var(--fs-sm);
    line-height: var(--lh-text);
    color: var(--text-dim);
  }
  .empty p {
    margin: 0;
  }
  .empty .empty-title {
    font-size: var(--fs-md);
    color: var(--text);
  }
  .empty button {
    min-height: var(--ctl-h);
  }
  .tree {
    flex: none;
    padding: 2px 0;
  }
  .tail {
    flex: 1;
    min-height: 32px;
    border-top: 2px solid transparent;
  }
  .tail.drop-line {
    border-top-color: var(--accent);
  }
  .row {
    position: relative;
    display: flex;
    align-items: center;
    gap: 3px;
    height: 24px;
    padding: 0 4px 0 calc(4px + var(--depth) * 14px);
    cursor: default;
    user-select: none;
    outline: none;
  }
  .row:hover {
    background: var(--hover-bg);
  }
  .row.selected {
    background: var(--select-bg);
  }
  .row.touched {
    background: var(--highlight-bg);
    box-shadow: inset 2px 0 0 var(--highlight);
  }
  .row.selected.touched {
    background: var(--select-bg);
  }
  .row:focus-visible {
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .row.off .name,
  .row.off .kind {
    opacity: 0.45;
  }
  /* Drop indicators. */
  .row.drop-before::before,
  .row.drop-after::after,
  .row.drop-first::after {
    content: '';
    position: absolute;
    right: 0;
    left: calc(4px + var(--depth) * 14px);
    height: 2px;
    background: var(--accent);
    pointer-events: none;
  }
  .row.drop-before::before {
    top: -1px;
  }
  .row.drop-after::after {
    bottom: -1px;
  }
  .row.drop-first::after {
    bottom: -1px;
    left: calc(18px + var(--depth) * 14px);
  }
  .row.drop-inside {
    box-shadow: inset 0 0 0 2px var(--accent);
  }
  .twisty {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    padding: 0;
    border: none;
    background: none;
    color: var(--text-dim);
  }
  .kind {
    display: inline-flex;
    flex: none;
    color: var(--text-dim);
  }
  .row.selected .kind {
    color: var(--text);
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .rename {
    flex: 1;
    min-width: 0;
    height: 20px;
    padding: 0 4px;
  }
  .touched-dot {
    display: inline-flex;
    flex: none;
    color: var(--highlight);
  }
  .id {
    flex: none;
    font-family: var(--mono);
    font-size: var(--fs-xs);
    color: var(--text-dim);
  }
  .eye {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: var(--ctl-h-sm);
    height: 22px;
    padding: 0;
    border: none;
    background: none;
    color: var(--text-dim);
  }
  .eye:hover:not(:disabled) {
    color: var(--text);
  }
  .eye.hidden-part {
    color: var(--warn);
  }
  .eye:disabled {
    opacity: 0.35;
  }
</style>
