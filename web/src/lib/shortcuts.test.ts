import { describe, expect, it } from 'vitest';
import { hasKey } from './i18n';
import {
  handleShortcut,
  installShortcuts,
  keyLabel,
  matchCommand,
  nextDisplay,
  runCommand,
  SHORTCUT_HELP,
  targetOwnsKey,
  ToolMemory,
  type KeyEventLike,
  type ShortcutActions,
  type ShortcutContext,
} from './shortcuts';
import type { CameraPreset, DisplayMode, EditTool, Mode, PaintTool, ViewCommand } from './types';

// ---- fakes -------------------------------------------------------------------------

type FakeEvent = KeyEventLike & { prevented: boolean };

function codeFor(key: string): string {
  if (/^[a-z]$/i.test(key)) return `Key${key.toUpperCase()}`;
  if (/^[0-9]$/.test(key)) return `Digit${key}`;
  if (key === ' ') return 'Space';
  return key;
}

function ev(key: string, opts: Partial<KeyEventLike> = {}): FakeEvent {
  const e: FakeEvent = {
    key,
    code: codeFor(key),
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    altKey: false,
    repeat: false,
    isComposing: false,
    target: null,
    prevented: false,
    preventDefault() {
      e.prevented = true;
    },
    ...opts,
  };
  return e;
}

const ctrl = (key: string, opts: Partial<KeyEventLike> = {}) => ev(key, { ctrlKey: true, ...opts });

interface FakeEditor {
  mode: Mode;
  editTool: EditTool;
  paintTool: PaintTool;
  display: DisplayMode;
  showGrid: boolean;
  sidebars: boolean;
  isolated: string[] | null;
  selection: string[];
  cameraPreset(p: CameraPreset): void;
  viewCommand(c: ViewCommand): void;
  notify(text: string): void;
}

function setup(mode: Mode = 'edit', mac = false) {
  const calls: string[] = [];
  const editor: FakeEditor = {
    mode,
    editTool: 'move',
    paintTool: 'pen',
    display: 'textured',
    showGrid: true,
    sidebars: true,
    isolated: null,
    selection: [],
    cameraPreset: (p) => void calls.push(`camera:${p}`),
    viewCommand: (c) => void calls.push(`view:${c.type}`),
    notify: (text) => void calls.push(`notify:${text}`),
  };
  const names: (keyof ShortcutActions)[] = [
    'undo',
    'redo',
    'copy',
    'cut',
    'paste',
    'duplicate',
    'remove',
    'rename',
    'selectAll',
    'invertSelection',
    'save',
    'addGroup',
  ];
  const actions = {} as ShortcutActions;
  for (const n of names) actions[n] = () => void calls.push(n);
  const ctx: ShortcutContext = { editor, actions, tools: new ToolMemory(), mac, isolateHint: 'hint' };
  const press = (e: FakeEvent) => handleShortcut(e, ctx);
  return { editor, calls, ctx, press };
}

/** A minimal element for targetOwnsKey. */
function el(tagName: string, attrs: { type?: string; role?: string; editable?: boolean; inDialog?: boolean } = {}) {
  return {
    tagName,
    type: attrs.type,
    isContentEditable: attrs.editable ?? false,
    getAttribute: (n: string) => (n === 'role' ? (attrs.role ?? null) : null),
    closest: (s: string) => (attrs.inDialog && s.includes('dialog') ? {} : null),
  };
}

// ---- matching --------------------------------------------------------------------------

describe('matchCommand', () => {
  const m = (e: KeyEventLike, mode: Mode = 'edit', mac = false) => matchCommand(e, mac, mode);

  it('maps the Ctrl shortcuts', () => {
    expect(m(ctrl('z'))).toBe('undo');
    expect(m(ctrl('Z', { shiftKey: true }))).toBe('redo');
    expect(m(ctrl('y'))).toBe('redo');
    expect(m(ctrl('c'))).toBe('copy');
    expect(m(ctrl('x'))).toBe('cut');
    expect(m(ctrl('v'))).toBe('paste');
    expect(m(ctrl('d'))).toBe('duplicate');
    expect(m(ctrl('a'))).toBe('selectAll');
    expect(m(ctrl('i'))).toBe('invertSelection');
    expect(m(ctrl('s'))).toBe('save');
    expect(m(ctrl('g'))).toBe('addGroup');
    expect(m(ctrl('b'))).toBe('toggleSidebars');
    expect(m(ctrl('q'))).toBeNull();
    expect(m(ctrl('S', { shiftKey: true }))).toBeNull();
  });

  it('maps the single keys of both modes', () => {
    expect(m(ev('Delete'))).toBe('delete');
    expect(m(ev('F2'))).toBe('rename');
    expect(m(ev('i'))).toBe('isolate');
    expect(m(ev('z'))).toBe('cycleDisplay');
    expect(m(ev('g'))).toBe('toggleGrid');
    expect(m(ev(' '))).toBe('swapTool');
    expect(m(ev('i'), 'paint')).toBe('isolate');
  });

  it('maps tool keys by mode', () => {
    expect(m(ev('v'))).toBe('tool.move');
    expect(m(ev('s'))).toBe('tool.resize');
    expect(m(ev('r'))).toBe('tool.rotate');
    expect(m(ev('p'))).toBe('tool.pivot');
    expect(m(ev('b'))).toBeNull();
    expect(m(ev('b'), 'paint')).toBe('tool.pen');
    expect(m(ev('e'), 'paint')).toBe('tool.eraser');
    expect(m(ev('u'), 'paint')).toBe('tool.shape');
    expect(m(ev('f'), 'paint')).toBe('tool.fill');
    expect(m(ev('k'), 'paint')).toBe('tool.picker');
    expect(m(ev('v'), 'paint')).toBeNull();
  });

  it('has no keys for adding cubes or switching modes', () => {
    for (const k of ['a', 'c', 'n', 'm', 'Tab', 'Enter', '1']) {
      expect(m(ev(k))).toBeNull();
      expect(m(ev(k), 'paint')).toBeNull();
    }
  });

  it('reads the numpad by code, whatever NumLock does', () => {
    const cases: [string, string][] = [
      ['Numpad1', 'camera.initial'],
      ['Numpad2', 'camera.bottom'],
      ['Numpad4', 'camera.south'],
      ['Numpad5', 'camera.projection'],
      ['Numpad6', 'camera.north'],
      ['Numpad7', 'camera.east'],
      ['Numpad8', 'camera.top'],
      ['Numpad9', 'camera.west'],
    ];
    for (const [code, cmd] of cases) {
      expect(m(ev(code.slice(-1), { code }))).toBe(cmd);
      expect(m(ev('End', { code }), 'paint')).toBe(cmd);
    }
    expect(m(ev('3', { code: 'Numpad3' }))).toBeNull();
    expect(m(ev('1'))).toBeNull(); // Digit1 is not the numpad
  });

  it('uses Cmd and Backspace on macOS', () => {
    expect(m(ev('z', { metaKey: true }), 'edit', true)).toBe('undo');
    expect(m(ev('z', { metaKey: true, shiftKey: true }), 'edit', true)).toBe('redo');
    expect(m(ev('s', { metaKey: true }), 'edit', true)).toBe('save');
    expect(m(ev('Backspace'), 'edit', true)).toBe('delete');
    expect(m(ev('Backspace'))).toBeNull();
    // the Windows key is the system's
    expect(m(ev('z', { metaKey: true }))).toBeNull();
  });

  it('ignores Alt, Shift and non-shortcut combinations', () => {
    expect(m(ctrl('z', { altKey: true }))).toBeNull();
    expect(m(ev('v', { altKey: true }))).toBeNull();
    expect(m(ev('V', { shiftKey: true }))).toBeNull();
    expect(m(ev('Delete', { shiftKey: true }))).toBeNull();
  });

  it('works with non-Latin keyboard layouts', () => {
    expect(m(ctrl('я', { code: 'KeyZ' }))).toBe('undo');
    expect(m(ev('м', { code: 'KeyV' }))).toBe('tool.move');
  });
});

describe('targetOwnsKey', () => {
  it('leaves typing to text fields', () => {
    expect(targetOwnsKey(el('INPUT', { type: 'text' }), 'z')).toBe(true);
    expect(targetOwnsKey(el('INPUT'), 'Delete')).toBe(true);
    expect(targetOwnsKey(el('INPUT', { type: 'number' }), 'z')).toBe(true);
    expect(targetOwnsKey(el('TEXTAREA'), 'a')).toBe(true);
    expect(targetOwnsKey(el('SELECT'), 'g')).toBe(true);
    expect(targetOwnsKey(el('DIV', { editable: true }), 'z')).toBe(true);
  });

  it('leaves Space and Enter to buttons and checkboxes', () => {
    expect(targetOwnsKey(el('INPUT', { type: 'checkbox' }), ' ')).toBe(true);
    expect(targetOwnsKey(el('INPUT', { type: 'checkbox' }), 'z')).toBe(false);
    expect(targetOwnsKey(el('BUTTON'), ' ')).toBe(true);
    expect(targetOwnsKey(el('BUTTON'), 'Enter')).toBe(true);
    expect(targetOwnsKey(el('BUTTON'), 'z')).toBe(false);
    expect(targetOwnsKey(el('DIV', { role: 'menuitem' }), ' ')).toBe(true);
  });

  it('leaves every key to dialogs', () => {
    expect(targetOwnsKey(el('BUTTON', { inDialog: true }), 'z')).toBe(true);
  });

  it('lets everything else through', () => {
    expect(targetOwnsKey(el('DIV'), 'z')).toBe(false);
    expect(targetOwnsKey(el('CANVAS'), ' ')).toBe(false);
    expect(targetOwnsKey(null, 'z')).toBe(false);
    expect(targetOwnsKey('text', 'z')).toBe(false);
  });
});

// ---- handling --------------------------------------------------------------------------

describe('handleShortcut', () => {
  it('runs commands and prevents the browser default', () => {
    const { press, calls } = setup();
    const save = ctrl('s');
    expect(press(save)).toBe(true);
    expect(save.prevented).toBe(true);
    expect(calls).toEqual(['save']);
    for (const [e, name] of [
      [ctrl('z'), 'undo'],
      [ctrl('y'), 'redo'],
      [ctrl('z', { shiftKey: true }), 'redo'],
      [ctrl('c'), 'copy'],
      [ctrl('x'), 'cut'],
      [ctrl('v'), 'paste'],
      [ctrl('d'), 'duplicate'],
      [ev('Delete'), 'remove'],
      [ev('F2'), 'rename'],
      [ctrl('a'), 'selectAll'],
      [ctrl('i'), 'invertSelection'],
      [ctrl('g'), 'addGroup'],
    ] as [FakeEvent, string][]) {
      calls.length = 0;
      expect(press(e)).toBe(true);
      expect(calls).toEqual([name]);
    }
  });

  it('does not touch keys that are not shortcuts', () => {
    const { press, calls } = setup();
    const e = ev('q');
    expect(press(e)).toBe(false);
    expect(e.prevented).toBe(false);
    expect(calls).toEqual([]);
  });

  it('ignores keys typed into inputs', () => {
    const { press, calls, editor } = setup();
    const e = ctrl('z', { target: el('INPUT', { type: 'text' }) });
    expect(press(e)).toBe(false);
    expect(e.prevented).toBe(false);
    expect(press(ev('Delete', { target: el('TEXTAREA') }))).toBe(false);
    expect(press(ev('g', { target: el('DIV', { editable: true }) }))).toBe(false);
    expect(calls).toEqual([]);
    expect(editor.showGrid).toBe(true);
  });

  it('is off while blocked or composing', () => {
    const { ctx, calls } = setup();
    let blocked = true;
    ctx.blocked = () => blocked;
    expect(handleShortcut(ctrl('z'), ctx)).toBe(false);
    blocked = false;
    expect(handleShortcut(ctrl('z', { isComposing: true }), ctx)).toBe(false);
    expect(handleShortcut(ev('Process'), ctx)).toBe(false);
    expect(handleShortcut(ctrl('z'), ctx)).toBe(true);
    expect(calls).toEqual(['undo']);
  });

  it('runs only undo and redo on key repeat', () => {
    const { press, calls, editor } = setup();
    const held = ev('g', { repeat: true });
    expect(press(held)).toBe(true);
    expect(held.prevented).toBe(true);
    expect(editor.showGrid).toBe(true);
    press(ctrl('z', { repeat: true }));
    press(ctrl('d', { repeat: true }));
    expect(calls).toEqual(['undo']);
  });

  it('leaves Ctrl+C to the browser when text is selected', () => {
    const { ctx, calls } = setup();
    ctx.hasTextSelection = () => true;
    const e = ctrl('c');
    expect(handleShortcut(e, ctx)).toBe(false);
    expect(e.prevented).toBe(false);
    expect(calls).toEqual([]);
    // other shortcuts still work
    expect(handleShortcut(ctrl('x'), ctx)).toBe(true);
  });
});

describe('view commands', () => {
  it('toggles the sidebars, the grid and cycles the display mode', () => {
    const { press, editor } = setup();
    press(ctrl('b'));
    expect(editor.sidebars).toBe(false);
    press(ctrl('b'));
    expect(editor.sidebars).toBe(true);
    press(ev('g'));
    expect(editor.showGrid).toBe(false);
    const seen: DisplayMode[] = [];
    for (let i = 0; i < 3; i++) {
      press(ev('z'));
      seen.push(editor.display);
    }
    expect(seen).toEqual(['solid', 'wireframe', 'textured']);
    expect(nextDisplay('wireframe')).toBe('textured');
  });

  it('isolates the selection and restores everything', () => {
    const { press, editor, calls } = setup();
    press(ev('i'));
    expect(editor.isolated).toBeNull();
    expect(calls).toEqual(['notify:hint']);
    editor.selection = ['c1', 'g2'];
    press(ev('i'));
    expect(editor.isolated).toEqual(['c1', 'g2']);
    editor.selection.push('c9'); // a copy was kept
    expect(editor.isolated).toEqual(['c1', 'g2']);
    press(ev('i'));
    expect(editor.isolated).toBeNull();
  });

  it('moves the camera', () => {
    const { press, calls } = setup();
    for (const n of [1, 2, 4, 6, 7, 8, 9, 5]) press(ev(String(n), { code: `Numpad${n}` }));
    expect(calls).toEqual([
      'camera:initial',
      'camera:bottom',
      'camera:south',
      'camera:north',
      'camera:east',
      'camera:top',
      'camera:west',
      'view:toggle_projection',
    ]);
  });
});

describe('tools', () => {
  it('selects edit tools and swaps back with Space', () => {
    const { press, editor } = setup('edit');
    press(ev('s'));
    expect(editor.editTool).toBe('resize');
    press(ev(' '));
    expect(editor.editTool).toBe('move');
    press(ev(' '));
    expect(editor.editTool).toBe('resize');
    press(ev('r'));
    press(ev(' '));
    expect(editor.editTool).toBe('resize');
    press(ev('p'));
    expect(editor.editTool).toBe('pivot');
  });

  it('notices tool changes made elsewhere (toolbar buttons)', () => {
    const { press, editor, ctx } = setup('edit');
    ctx.tools.note('edit', 'move');
    editor.editTool = 'rotate';
    ctx.tools.note('edit', 'rotate');
    press(ev(' '));
    expect(editor.editTool).toBe('move');
  });

  it('does nothing on Space without a previous tool', () => {
    const { press, editor } = setup('edit');
    press(ev(' '));
    expect(editor.editTool).toBe('move');
  });

  it('keeps separate tool memories per mode', () => {
    const { press, editor } = setup('paint');
    press(ev('k'));
    expect(editor.paintTool).toBe('picker');
    press(ev('f'));
    expect(editor.paintTool).toBe('fill');
    press(ev(' '));
    expect(editor.paintTool).toBe('picker');
    editor.mode = 'edit';
    press(ev(' '));
    expect(editor.editTool).toBe('move');
    editor.mode = 'paint';
    press(ev(' '));
    expect(editor.paintTool).toBe('fill');
  });

  it('cycles line and rectangle with U', () => {
    const { press, editor } = setup('paint');
    press(ev('u'));
    expect(editor.paintTool).toBe('line');
    press(ev('u'));
    expect(editor.paintTool).toBe('rect');
    press(ev('u'));
    expect(editor.paintTool).toBe('line');
    press(ev('u'));
    press(ev('b'));
    expect(editor.paintTool).toBe('pen');
    press(ev('u'));
    expect(editor.paintTool).toBe('rect'); // the last shape used
    press(ev('e'));
    expect(editor.paintTool).toBe('eraser');
  });

  it('remembers tools in ToolMemory', () => {
    const mem = new ToolMemory();
    expect(mem.previous('edit', 'move')).toBeNull();
    mem.note('edit', 'resize');
    expect(mem.previous('edit', 'resize')).toBe('move');
    expect(mem.nextShape('pen')).toBe('line');
    mem.note('paint', 'rect');
    expect(mem.nextShape('pen')).toBe('rect');
    expect(mem.nextShape('rect')).toBe('line');
  });

  it('runs commands directly', () => {
    const { ctx, editor } = setup('paint');
    runCommand('tool.fill', ctx);
    expect(editor.paintTool).toBe('fill');
    runCommand('toggleGrid', ctx);
    expect(editor.showGrid).toBe(false);
  });
});

describe('installShortcuts', () => {
  it('adds and removes one keydown listener', () => {
    const { ctx, calls } = setup();
    const listeners = new Map<string, (e: KeyboardEvent) => void>();
    const target = {
      addEventListener: (type: string, fn: (e: KeyboardEvent) => void) => void listeners.set(type, fn),
      removeEventListener: (type: string, fn: (e: KeyboardEvent) => void) => {
        if (listeners.get(type) === fn) listeners.delete(type);
      },
    } as unknown as Pick<Window, 'addEventListener' | 'removeEventListener'>;
    const off = installShortcuts(ctx, target);
    expect([...listeners.keys()]).toEqual(['keydown']);
    listeners.get('keydown')!(ctrl('s') as unknown as KeyboardEvent);
    expect(calls).toEqual(['save']);
    off();
    expect(listeners.size).toBe(0);
  });
});

describe('help table', () => {
  it('shows keys for the platform', () => {
    expect(keyLabel('Ctrl+Shift+Z', false)).toBe('Ctrl+Shift+Z');
    expect(keyLabel('Ctrl+Shift+Z', true)).toBe('⇧⌘Z');
    expect(keyLabel('Ctrl+S', true)).toBe('⌘S');
    expect(keyLabel('Delete', true)).toBe('⌫');
    expect(keyLabel('F2', true)).toBe('F2');
  });

  it('has a translated name for every row', () => {
    for (const row of SHORTCUT_HELP) expect(hasKey(row.action), row.action).toBe(true);
  });

  it('lists every key the handler knows', () => {
    const { ctx } = setup();
    for (const row of SHORTCUT_HELP) {
      for (const combo of row.keys) {
        const parts = combo.split('+');
        let key = parts.pop()!;
        let code = codeFor(key.length === 1 ? key.toLowerCase() : key);
        if (key.startsWith('Num')) {
          code = `Numpad${key.slice(3)}`;
          key = key.slice(3);
        }
        if (key === 'Space') {
          key = ' ';
          code = 'Space';
        }
        const e = ev(key.length === 1 ? key.toLowerCase() : key, {
          code,
          ctrlKey: parts.includes('Ctrl'),
          shiftKey: parts.includes('Shift'),
        });
        expect(matchCommand(e, false, row.mode ?? ctx.editor.mode), `${row.action} ${combo}`).not.toBeNull();
      }
    }
  });
});
