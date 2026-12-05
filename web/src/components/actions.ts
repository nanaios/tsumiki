// The editor's part commands, shared by the top bar, the outliner (buttons,
// context menu, drag and drop), the properties panel and the keyboard
// shortcuts. Every change goes to the server as edit ops with a short label
// in the UI language; nothing here touches editor.doc.
//
// Editor.svelte creates the actions once (createActions(editor, hooks)) and
// provides them to its children with provideActions(); components read them
// with useActions().

import { getContext, setContext } from 'svelte';
import { copySelection, cutSelection, pasteClipboard, clipboard, type PartClipboard } from '../lib/clipboard';
import { t } from '../lib/i18n';
import {
  aliasesFor,
  checkPartName,
  deleteOp,
  duplicateOp,
  ensureEditable,
  insertionAt,
  insertionPoint,
  isCube,
  isGroup,
  mirrorCopyOp,
  moveOps,
  newCubeOp,
  newGroupOp,
  outlineOrder,
  placementUnchanged,
  resolveAliases,
  setOp,
  targetLabel,
  topLevel,
  wrapInGroupOps,
  type Axis,
  type EditOp,
  type EditTarget,
  type Placement,
  type SetFields,
} from '../lib/ops';
import type { AckMessage, HistoryState } from '../lib/types';

/** The editor state the commands use (the `editor` singleton satisfies it). */
export interface ActionEditor extends EditTarget {
  readonly history: HistoryState;
  forceDialog: boolean;
  undo(): Promise<void>;
  redo(): Promise<void>;
  save(): Promise<void>;
  exportJSON(): Promise<AckMessage>;
  releaseLock(): Promise<void>;
}

/** UI hooks the commands call back into. */
export interface UIHooks {
  /** Starts the inline rename of a part in the outliner. */
  startRename(id: string): void;
}

export type EditorActions = ReturnType<typeof createActions>;

export function createActions(ed: ActionEditor, hooks: UIHooks, cb: PartClipboard = clipboard) {
  /** Sends ops; on success selects the parts the given aliases resolve to. */
  async function send(ops: EditOp[], label: string, selectAliases?: string | string[]): Promise<boolean> {
    const ack = await ed.sendEdit(ops, label);
    if (ack.ok && selectAliases) {
      const ids = resolveAliases(ack.result?.aliases, selectAliases);
      if (ids.length > 0) ed.select(ids);
    }
    return ack.ok;
  }

  /** The top-level parts of ids (default: the selection). */
  function targets(ids?: string[]): string[] {
    const doc = ed.doc;
    if (!doc) return [];
    return topLevel(doc, ids ?? ed.selection);
  }

  return {
    async undo(): Promise<void> {
      if (!ensureEditable(ed) || !ed.history.can_undo) return;
      await ed.undo();
    },

    async redo(): Promise<void> {
      if (!ensureEditable(ed) || !ed.history.can_redo) return;
      await ed.redo();
    },

    async save(): Promise<void> {
      if (!ed.doc) return;
      await ed.save();
    },

    /** Writes the Minecraft JSON model (block and item models only). */
    async exportJSON(): Promise<void> {
      const doc = ed.doc;
      if (!doc) return;
      if (doc.kind === 'entity') {
        ed.notify(t('menu.exportEntity'), 'error');
        return;
      }
      await ed.exportJSON();
    },

    copy(): void {
      copySelection(ed, cb);
    },

    async cut(): Promise<boolean> {
      return cutSelection(ed, cb);
    },

    async paste(): Promise<string[]> {
      return pasteClipboard(ed, cb);
    },

    /** Whether something can be pasted (for menus). */
    canPaste(): boolean {
      return cb.get() !== null;
    },

    /** Duplicates the parts in place and selects the copies (Ctrl+D). */
    async duplicate(ids?: string[]): Promise<boolean> {
      const top = targets(ids);
      if (top.length === 0 || !ensureEditable(ed)) return false;
      const as = aliasesFor('d', top.length);
      return send([duplicateOp(top, { as })], t('op.duplicate', { target: targetLabel(top) }), as);
    },

    /** Deletes the parts (groups with their subtree) (Delete). */
    async remove(ids?: string[]): Promise<boolean> {
      const top = targets(ids);
      if (top.length === 0 || !ensureEditable(ed)) return false;
      return send([deleteOp(top)], t('op.delete', { target: targetLabel(top) }));
    },

    /** Starts renaming a part in the outliner (F2). */
    rename(id?: string): void {
      const doc = ed.doc;
      const target = id ?? ed.selection[0];
      if (!doc || !target || (!isCube(doc, target) && !isGroup(doc, target))) return;
      if (!ensureEditable(ed)) return;
      hooks.startRename(target);
    },

    /** Renames a part (the outliner's inline rename). */
    async renameTo(id: string, name: string): Promise<boolean> {
      const doc = ed.doc;
      if (!doc) return false;
      const old = doc.cubes[id]?.name ?? doc.groups[id]?.name;
      if (old === undefined || old === name) return false;
      const err = checkPartName(name);
      if (err) {
        ed.notify(err, 'error');
        return false;
      }
      if (!ensureEditable(ed)) return false;
      return send([setOp(id, { name })], t('op.rename', { target: id }));
    },

    /** Mirrored copies across the plane through 0 on the axis, selected afterwards. */
    async mirrorCopy(ids?: string[], axis: Axis = 'x'): Promise<boolean> {
      const top = targets(ids);
      if (top.length === 0 || !ensureEditable(ed)) return false;
      const as = aliasesFor('m', top.length);
      return send([mirrorCopyOp(top, { axis, as })], t('op.mirrorCopy', { target: targetLabel(top) }), as);
    },

    /** Selects every cube (every group when there are no cubes) (Ctrl+A). */
    selectAll(): void {
      const doc = ed.doc;
      if (!doc) return;
      const order = outlineOrder(doc);
      const cubes = order.filter((id) => isCube(doc, id));
      ed.select(cubes.length > 0 ? cubes : order);
    },

    /** Selects the cubes that are not selected (Ctrl+I). */
    invertSelection(): void {
      const doc = ed.doc;
      if (!doc) return;
      const order = outlineOrder(doc);
      const cubes = order.filter((id) => isCube(doc, id));
      const pool = cubes.length > 0 ? cubes : order;
      const sel = new Set(ed.selection);
      ed.select(pool.filter((id) => !sel.has(id)));
    },

    /** Adds a cube in the selected group / after the selected cube / at the root, or at a context-menu target. */
    async addCube(target?: string | null): Promise<boolean> {
      const doc = ed.doc;
      if (!doc || !ensureEditable(ed)) return false;
      const place: Placement = target === undefined ? insertionPoint(doc, ed.selection) : insertionAt(doc, target);
      return send([newCubeOp(doc, place)], t('op.addCube'), '$new');
    },

    /** Ctrl+G and the toolbar button: puts the selected parts into a new group (an empty group when nothing is selected). */
    async addGroup(): Promise<boolean> {
      const doc = ed.doc;
      if (!doc || !ensureEditable(ed)) return false;
      const top = topLevel(doc, ed.selection);
      if (top.length === 0) return send([newGroupOp({ parent: '' })], t('op.addGroup'), '$new');
      return send(wrapInGroupOps(doc, top), t('op.groupParts', { target: targetLabel(top) }), '$new');
    },

    /** Adds an empty group inside a group / after a cube / at the root (context menu). */
    async addGroupAt(target: string | null): Promise<boolean> {
      const doc = ed.doc;
      if (!doc || !ensureEditable(ed)) return false;
      return send([newGroupOp(insertionAt(doc, target))], t('op.addGroup'), '$new');
    },

    /** Shows or hides parts (the outliner's eye button). */
    async setVisible(ids: string[], visible: boolean): Promise<boolean> {
      if (ids.length === 0 || !ensureEditable(ed)) return false;
      return send([setOp(ids, { visible })], t(visible ? 'op.show' : 'op.hide', { target: targetLabel(ids) }));
    },

    /** Moves parts to another parent / position (outliner drag and drop). */
    async moveTo(ids: string[], place: Required<Placement>): Promise<boolean> {
      const doc = ed.doc;
      if (!doc || ids.length === 0) return false;
      if (placementUnchanged(doc, ids, place)) return false;
      if (!ensureEditable(ed)) return false;
      return send(moveOps(doc, ids, place), t('op.reorder', { target: targetLabel(ids) }));
    },

    /** Sets fields of parts (properties panel). `field` names the change in the label. */
    async setFields(ids: string[], fields: SetFields, field: string): Promise<boolean> {
      if (ids.length === 0 || !ensureEditable(ed)) return false;
      return send([setOp(ids, fields)], t('op.set', { target: targetLabel(ids), field }));
    },

    /** Sends arbitrary ops with a label (properties panel batches). */
    async apply(ops: EditOp[], label: string): Promise<boolean> {
      if (ops.length === 0 || !ensureEditable(ed)) return false;
      return send(ops, label);
    },

    /** "Give to Claude": releases the human lock. */
    async giveToClaude(): Promise<void> {
      await ed.releaseLock();
    },

    /** Opens the force-unlock confirmation dialog. */
    forceTake(): void {
      ed.forceDialog = true;
    },
  };
}

const ACTIONS_KEY = Symbol('tsumiki.actions');

/** Makes the actions available to the calling component's children (call during component init). */
export function provideActions(actions: EditorActions): void {
  setContext(ACTIONS_KEY, actions);
}

/** The actions provided by Editor.svelte (call during component init). */
export function useActions(): EditorActions {
  const a = getContext<EditorActions | undefined>(ACTIONS_KEY);
  if (!a) throw new Error('editor actions are not provided (use the component inside Editor.svelte)');
  return a;
}
