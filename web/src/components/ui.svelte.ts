// UI state of the editor shell that several components share: the inline
// rename in the outliner, the collapsed outliner groups, the open dialog and
// menus (keyboard shortcuts are off while they are open) and the panel
// layout (sizes and visibility, see layout.ts). Nothing here is part of the
// model or sent to the server; the layout is kept in localStorage.

import { clampLayout, LAYOUT_DEFAULT, type Layout } from './layout';

const LAYOUT_KEY = 'tsumiki.layout';

function loadLayout(): Layout {
  try {
    const s = typeof localStorage !== 'undefined' ? localStorage.getItem(LAYOUT_KEY) : null;
    if (s) return clampLayout(JSON.parse(s) as Partial<Record<keyof Layout, unknown>>);
  } catch {
    // storage disabled or broken JSON: defaults
  }
  return { ...LAYOUT_DEFAULT };
}

export type ShellDialog = 'shortcuts';

class ShellUI {
  /** The part being renamed inline in the outliner ("" = none). */
  renaming = $state('');
  /** The open dialog of the shell (the force dialog is editor.forceDialog). */
  dialog = $state<ShellDialog | null>(null);
  /** Number of open popup menus (keyboard shortcuts are off while > 0). */
  menus = $state(0);
  layout = $state<Layout>(loadLayout());
  /** Outliner groups the user collapsed (groups are open by default; kept while the sidebars are hidden). */
  collapsed = $state.raw<ReadonlySet<string>>(new Set());

  /** Whether shortcuts must stay off (a dialog or menu is open, or a part is being renamed). */
  get busy(): boolean {
    return this.dialog !== null || this.menus > 0 || this.renaming !== '';
  }

  /** Opens or closes a group in the outliner. */
  setCollapsed(ids: string[], collapsed: boolean): void {
    const next = new Set(this.collapsed);
    for (const id of ids) {
      if (collapsed) next.add(id);
      else next.delete(id);
    }
    if (next.size !== this.collapsed.size || [...next].some((id) => !this.collapsed.has(id))) this.collapsed = next;
  }

  /** Changes one panel size (clamped) and remembers it. */
  setSize(key: 'left' | 'right' | 'rightPaint' | 'split' | 'splitPaint', v: number): void {
    this.setLayout({ [key]: v } as Partial<Layout>);
  }

  /** Changes panel sizes or visibility (clamped) and remembers them. */
  setLayout(patch: Partial<Layout>): void {
    this.layout = clampLayout({ ...this.layout, ...patch });
    try {
      localStorage.setItem(LAYOUT_KEY, JSON.stringify(this.layout));
    } catch {
      // not persisted
    }
  }
}

/** The address of the model list page (this page without the query). */
export function listHref(): string {
  return typeof location !== 'undefined' && location.pathname ? location.pathname : '/';
}

/** The shell UI state of this page. */
export const ui = new ShellUI();
