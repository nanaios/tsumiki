// Keyboard shortcuts of the editor (contract section 14). Blockbench's
// default keys where it has them, Tsumiki's own for fill (F) and the
// eyedropper (K). Editor.svelte installs one global keydown handler with
// installShortcuts().
//
//   Ctrl+Z undo · Ctrl+Y / Ctrl+Shift+Z redo · Ctrl+C / X / V copy, cut,
//   paste parts · Ctrl+D duplicate · Delete delete · F2 rename ·
//   Ctrl+A select all · Ctrl+I invert selection · Ctrl+S save ·
//   Ctrl+G add group · Ctrl+B sidebars · I isolate · Z display mode ·
//   G pixel grid · Space previous tool · numpad 1 initial, 2 bottom,
//   4 south, 6 north, 7 east, 8 top, 9 west camera, numpad 5 projection
//   edit mode: V move, S resize, R rotate, P pivot
//   paint mode: B pen, E eraser, U line/rectangle, F fill, K eyedropper
//
// On macOS Cmd stands for Ctrl and Backspace for Delete. Keys are ignored
// while the user types in a text field, a dialog has the focus, or a modal
// is open. There are no keys for adding a cube or switching the mode
// (buttons only, as in Blockbench).

import type { CameraPreset, DisplayMode, EditTool, Mode, PaintTool, ViewCommand } from './types';

/** The parts of a KeyboardEvent the handler reads (tests pass plain objects). */
export interface KeyEventLike {
  key: string;
  code: string;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
  repeat?: boolean;
  isComposing?: boolean;
  target: unknown;
  preventDefault(): void;
}

/** The editor state the shortcuts change directly (the `editor` singleton satisfies it). */
export interface ShortcutEditor {
  mode: Mode;
  editTool: EditTool;
  paintTool: PaintTool;
  display: DisplayMode;
  showGrid: boolean;
  sidebars: boolean;
  isolated: string[] | null;
  readonly selection: string[];
  cameraPreset(p: CameraPreset): void;
  viewCommand(c: ViewCommand): void;
  notify(text: string, kind?: 'info' | 'error' | 'request'): void;
}

/** Commands that need more than a state change (implemented in components/actions.ts). */
export interface ShortcutActions {
  undo(): void;
  redo(): void;
  copy(): void;
  cut(): void;
  paste(): void;
  duplicate(): void;
  remove(): void;
  rename(): void;
  selectAll(): void;
  invertSelection(): void;
  save(): void;
  addGroup(): void;
}

export interface ShortcutContext {
  editor: ShortcutEditor;
  actions: ShortcutActions;
  tools: ToolMemory;
  /** macOS: Cmd = Ctrl, Backspace = Delete. */
  mac: boolean;
  /** True while a dialog or a menu is open: shortcuts are off. */
  blocked?: () => boolean;
  /** True when text is selected on the page: Ctrl+C then copies the text, not parts. */
  hasTextSelection?: () => boolean;
  /** Message shown when I is pressed with nothing selected. */
  isolateHint?: string;
}

export type Command =
  | 'undo'
  | 'redo'
  | 'copy'
  | 'cut'
  | 'paste'
  | 'duplicate'
  | 'delete'
  | 'rename'
  | 'selectAll'
  | 'invertSelection'
  | 'save'
  | 'addGroup'
  | 'toggleSidebars'
  | 'isolate'
  | 'cycleDisplay'
  | 'toggleGrid'
  | 'swapTool'
  | 'tool.move'
  | 'tool.resize'
  | 'tool.rotate'
  | 'tool.pivot'
  | 'tool.pen'
  | 'tool.eraser'
  | 'tool.shape'
  | 'tool.fill'
  | 'tool.picker'
  | 'camera.initial'
  | 'camera.bottom'
  | 'camera.south'
  | 'camera.north'
  | 'camera.east'
  | 'camera.top'
  | 'camera.west'
  | 'camera.projection';

/** Commands that repeat while the key is held; the others run once per press. */
const REPEATABLE = new Set<Command>(['undo', 'redo']);

const MOD_KEYS: Record<string, Command> = {
  y: 'redo',
  c: 'copy',
  x: 'cut',
  v: 'paste',
  d: 'duplicate',
  a: 'selectAll',
  i: 'invertSelection',
  s: 'save',
  g: 'addGroup',
  b: 'toggleSidebars',
};

const NUMPAD: Record<string, Command> = {
  Numpad1: 'camera.initial',
  Numpad2: 'camera.bottom',
  Numpad4: 'camera.south',
  Numpad5: 'camera.projection',
  Numpad6: 'camera.north',
  Numpad7: 'camera.east',
  Numpad8: 'camera.top',
  Numpad9: 'camera.west',
};

const EDIT_KEYS: Record<string, Command> = { v: 'tool.move', s: 'tool.resize', r: 'tool.rotate', p: 'tool.pivot' };
const PAINT_KEYS: Record<string, Command> = { b: 'tool.pen', e: 'tool.eraser', u: 'tool.shape', f: 'tool.fill', k: 'tool.picker' };
const COMMON_KEYS: Record<string, Command> = { ' ': 'swapTool', i: 'isolate', z: 'cycleDisplay', g: 'toggleGrid' };

const CAMERA: Partial<Record<Command, CameraPreset>> = {
  'camera.initial': 'initial',
  'camera.bottom': 'bottom',
  'camera.south': 'south',
  'camera.north': 'north',
  'camera.east': 'east',
  'camera.top': 'top',
  'camera.west': 'west',
};

const EDIT_TOOLS: EditTool[] = ['move', 'resize', 'rotate', 'pivot'];
const PAINT_TOOLS: PaintTool[] = ['pen', 'eraser', 'fill', 'gradient', 'picker', 'line', 'rect'];
const DISPLAY_ORDER: DisplayMode[] = ['textured', 'solid', 'wireframe'];

/** The letter of a key press, independent of Shift and of non-Latin layouts ("z" for Ctrl+Shift+Z or Cyrillic "я"). */
function letterOf(e: KeyEventLike): string {
  if (/^[a-z]$/i.test(e.key)) return e.key.toLowerCase();
  const m = /^Key([A-Z])$/.exec(e.code);
  if (m && e.key.length === 1 && e.key !== ' ') return m[1].toLowerCase();
  return e.key;
}

/** Maps a key press to a command (null = not a shortcut). Pure; mode decides the tool keys. */
export function matchCommand(e: KeyEventLike, mac: boolean, mode: Mode): Command | null {
  // Alt: AltGr is Ctrl+Alt on some layouts, and Alt picks colors while painting.
  if (e.altKey) return null;
  // The Windows key is the system's.
  if (!mac && e.metaKey) return null;
  const mod = mac ? e.metaKey || e.ctrlKey : e.ctrlKey;
  const k = letterOf(e);
  if (mod) {
    if (k === 'z') return e.shiftKey ? 'redo' : 'undo';
    if (e.shiftKey) return null;
    return MOD_KEYS[k] ?? null;
  }
  const cam = NUMPAD[e.code];
  if (cam) return e.shiftKey ? null : cam;
  if (e.key === 'Delete' || (mac && e.key === 'Backspace')) return e.shiftKey ? null : 'delete';
  if (e.key === 'F2') return e.shiftKey ? null : 'rename';
  if (e.shiftKey) return null;
  const common = COMMON_KEYS[k];
  if (common) return common;
  // The display tab has no tools.
  if (mode === 'display') return null;
  return (mode === 'edit' ? EDIT_KEYS[k] : PAINT_KEYS[k]) ?? null;
}

/** The modes that have tools (the display tab has none). */
type ToolMode = Exclude<Mode, 'display'>;

const TEXT_INPUT_TYPES = new Set([
  'text',
  'search',
  'email',
  'password',
  'url',
  'tel',
  'number',
  'date',
  'datetime-local',
  'month',
  'week',
  'time',
]);

/** Whether the key belongs to the focused element (typing, or Space/Enter on a button or checkbox). */
export function targetOwnsKey(target: unknown, key: string): boolean {
  if (!target || typeof target !== 'object') return false;
  const el = target as {
    tagName?: unknown;
    type?: unknown;
    isContentEditable?: unknown;
    getAttribute?: unknown;
    closest?: unknown;
  };
  if (el.isContentEditable === true) return true;
  if (typeof el.closest === 'function' && (el.closest as (s: string) => unknown).call(el, '[role="dialog"]')) return true;
  const tag = typeof el.tagName === 'string' ? el.tagName.toUpperCase() : '';
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (tag === 'INPUT') {
    const type = typeof el.type === 'string' ? el.type.toLowerCase() : 'text';
    if (TEXT_INPUT_TYPES.has(type)) return true;
    return key === ' ' || key === 'Enter' || key.startsWith('Arrow');
  }
  const role = typeof el.getAttribute === 'function' ? (el.getAttribute as (n: string) => unknown).call(el, 'role') : null;
  if (tag === 'BUTTON' || tag === 'A' || tag === 'SUMMARY' || role === 'button' || role === 'menuitem') {
    return key === ' ' || key === 'Enter';
  }
  return false;
}

/**
 * Remembers the current and the previous tool of each mode (Space swaps
 * them) and the last shape tool (U). Editor.svelte notes every tool change.
 */
export class ToolMemory {
  private cur: Record<ToolMode, string | null> = { edit: null, paint: null };
  private prev: Record<ToolMode, string | null> = { edit: null, paint: null };
  /** The shape tool U picks when neither shape is active. */
  lastShape: 'line' | 'rect' = 'line';

  /** Records that the mode's tool is now `tool`. */
  note(mode: ToolMode, tool: string): void {
    if (this.cur[mode] === tool) return;
    this.prev[mode] = this.cur[mode];
    this.cur[mode] = tool;
    if (mode === 'paint' && (tool === 'line' || tool === 'rect')) this.lastShape = tool;
  }

  /** The tool Space switches to from `current` (null when there is none). */
  previous(mode: ToolMode, current: string): string | null {
    this.note(mode, current);
    const p = this.prev[mode];
    return p !== null && p !== current ? p : null;
  }

  /** The tool U switches to: line <-> rect, or the last shape used. */
  nextShape(current: PaintTool): 'line' | 'rect' {
    if (current === 'line') return 'rect';
    if (current === 'rect') return 'line';
    return this.lastShape;
  }
}

/** The tool memory of this page. */
export const toolMemory = new ToolMemory();

function setEditTool(ctx: ShortcutContext, tool: EditTool): void {
  ctx.tools.note('edit', ctx.editor.editTool);
  ctx.editor.editTool = tool;
  ctx.tools.note('edit', tool);
}

function setPaintTool(ctx: ShortcutContext, tool: PaintTool): void {
  ctx.tools.note('paint', ctx.editor.paintTool);
  ctx.editor.paintTool = tool;
  ctx.tools.note('paint', tool);
}

/** The display mode after `d` (Z cycles textured -> solid -> wireframe). */
export function nextDisplay(d: DisplayMode): DisplayMode {
  return DISPLAY_ORDER[(DISPLAY_ORDER.indexOf(d) + 1) % DISPLAY_ORDER.length];
}

/** Runs a command. */
export function runCommand(cmd: Command, ctx: ShortcutContext): void {
  const ed = ctx.editor;
  const a = ctx.actions;
  const cam = CAMERA[cmd];
  if (cam) {
    ed.cameraPreset(cam);
    return;
  }
  switch (cmd) {
    case 'undo':
      return a.undo();
    case 'redo':
      return a.redo();
    case 'copy':
      return a.copy();
    case 'cut':
      return a.cut();
    case 'paste':
      return a.paste();
    case 'duplicate':
      return a.duplicate();
    case 'delete':
      return a.remove();
    case 'rename':
      return a.rename();
    case 'selectAll':
      return a.selectAll();
    case 'invertSelection':
      return a.invertSelection();
    case 'save':
      return a.save();
    case 'addGroup':
      return a.addGroup();
    case 'toggleSidebars':
      ed.sidebars = !ed.sidebars;
      return;
    case 'isolate':
      if (ed.isolated) ed.isolated = null;
      else if (ed.selection.length > 0) ed.isolated = [...ed.selection];
      else if (ctx.isolateHint) ed.notify(ctx.isolateHint);
      return;
    case 'cycleDisplay':
      ed.display = nextDisplay(ed.display);
      return;
    case 'toggleGrid':
      ed.showGrid = !ed.showGrid;
      return;
    case 'swapTool': {
      if (ed.mode === 'edit') {
        const p = ctx.tools.previous('edit', ed.editTool);
        if (p && (EDIT_TOOLS as string[]).includes(p)) setEditTool(ctx, p as EditTool);
      } else if (ed.mode === 'paint') {
        const p = ctx.tools.previous('paint', ed.paintTool);
        if (p && (PAINT_TOOLS as string[]).includes(p)) setPaintTool(ctx, p as PaintTool);
      }
      return;
    }
    case 'tool.move':
      return setEditTool(ctx, 'move');
    case 'tool.resize':
      return setEditTool(ctx, 'resize');
    case 'tool.rotate':
      return setEditTool(ctx, 'rotate');
    case 'tool.pivot':
      return setEditTool(ctx, 'pivot');
    case 'tool.pen':
      return setPaintTool(ctx, 'pen');
    case 'tool.eraser':
      return setPaintTool(ctx, 'eraser');
    case 'tool.fill':
      return setPaintTool(ctx, 'fill');
    case 'tool.picker':
      return setPaintTool(ctx, 'picker');
    case 'tool.shape':
      return setPaintTool(ctx, ctx.tools.nextShape(ed.paintTool));
    case 'camera.projection':
      ed.viewCommand({ type: 'toggle_projection' });
      return;
  }
}

/**
 * Handles a keydown: runs the matching command and prevents the browser's
 * default (Ctrl+S save page, Ctrl+D bookmark, ...). Returns whether the
 * key was a shortcut.
 */
export function handleShortcut(e: KeyEventLike, ctx: ShortcutContext): boolean {
  if (e.isComposing || e.key === 'Process' || e.key === 'Dead' || e.key === 'Unidentified') return false;
  if (ctx.blocked?.()) return false;
  if (targetOwnsKey(e.target, e.key)) return false;
  const cmd = matchCommand(e, ctx.mac, ctx.editor.mode);
  if (!cmd) return false;
  if (cmd === 'copy' && ctx.hasTextSelection?.()) return false;
  e.preventDefault();
  if (e.repeat && !REPEATABLE.has(cmd)) return true;
  runCommand(cmd, ctx);
  return true;
}

/** Installs the global keydown handler; returns the function that removes it. */
export function installShortcuts(
  ctx: ShortcutContext,
  target: Pick<Window, 'addEventListener' | 'removeEventListener'> = window,
): () => void {
  const onKey = (e: KeyboardEvent) => {
    handleShortcut(e, ctx);
  };
  target.addEventListener('keydown', onKey);
  return () => target.removeEventListener('keydown', onKey);
}

/** Whether the browser runs on macOS (or iOS). */
export function isMac(): boolean {
  if (typeof navigator === 'undefined') return false;
  const n = navigator as Navigator & { userAgentData?: { platform?: string } };
  const p = n.userAgentData?.platform || n.platform || n.userAgent || '';
  return /mac|iphone|ipad|ipod/i.test(p);
}

/**
 * Shows a key combination for the platform: "Ctrl+Shift+Z" stays on
 * Windows/Linux and becomes "⇧⌘Z" on macOS; "Delete" becomes "⌫".
 */
export function keyLabel(combo: string, mac: boolean): string {
  if (!mac) return combo;
  const parts = combo.split('+');
  const key = parts.pop() ?? '';
  const mods = new Set(parts);
  // macOS order: Option, Shift, Command (Ctrl stands for Command).
  let out = '';
  if (mods.has('Alt')) out += '⌥';
  if (mods.has('Shift')) out += '⇧';
  if (mods.has('Ctrl')) out += '⌘';
  return out + (key === 'Delete' ? '⌫' : key);
}

/** One row of the shortcut help: i18n key of the action and the keys. */
export interface ShortcutHelp {
  action: string;
  keys: string[];
  /** Only in this mode. */
  mode?: Mode;
}

/** The shortcut table shown in the help dialog (i18n keys under "help."). */
export const SHORTCUT_HELP: ShortcutHelp[] = [
  { action: 'help.undo', keys: ['Ctrl+Z'] },
  { action: 'help.redo', keys: ['Ctrl+Y', 'Ctrl+Shift+Z'] },
  { action: 'help.copy', keys: ['Ctrl+C'] },
  { action: 'help.cut', keys: ['Ctrl+X'] },
  { action: 'help.paste', keys: ['Ctrl+V'] },
  { action: 'help.duplicate', keys: ['Ctrl+D'] },
  { action: 'help.delete', keys: ['Delete'] },
  { action: 'help.rename', keys: ['F2'] },
  { action: 'help.selectAll', keys: ['Ctrl+A'] },
  { action: 'help.invert', keys: ['Ctrl+I'] },
  { action: 'help.save', keys: ['Ctrl+S'] },
  { action: 'help.addGroup', keys: ['Ctrl+G'] },
  { action: 'help.sidebars', keys: ['Ctrl+B'] },
  { action: 'help.isolate', keys: ['I'] },
  { action: 'help.display', keys: ['Z'] },
  { action: 'help.grid', keys: ['G'] },
  { action: 'help.swapTool', keys: ['Space'] },
  { action: 'tool.move', keys: ['V'], mode: 'edit' },
  { action: 'tool.resize', keys: ['S'], mode: 'edit' },
  { action: 'tool.rotate', keys: ['R'], mode: 'edit' },
  { action: 'tool.pivot', keys: ['P'], mode: 'edit' },
  { action: 'tool.pen', keys: ['B'], mode: 'paint' },
  { action: 'tool.eraser', keys: ['E'], mode: 'paint' },
  { action: 'help.shape', keys: ['U'], mode: 'paint' },
  { action: 'tool.fill', keys: ['F'], mode: 'paint' },
  { action: 'tool.picker', keys: ['K'], mode: 'paint' },
  { action: 'help.cam.initial', keys: ['Num1'] },
  { action: 'help.cam.bottom', keys: ['Num2'] },
  { action: 'help.cam.south', keys: ['Num4'] },
  { action: 'help.cam.north', keys: ['Num6'] },
  { action: 'help.cam.east', keys: ['Num7'] },
  { action: 'help.cam.top', keys: ['Num8'] },
  { action: 'help.cam.west', keys: ['Num9'] },
  { action: 'help.projection', keys: ['Num5'] },
];
