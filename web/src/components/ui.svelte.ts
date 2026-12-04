// UI state of the editor shell that several components share: the inline
// rename in the outliner, the collapsed outliner groups, the open dialog and
// menus (keyboard shortcuts are off while they are open) and the panel sizes. Nothing here is part of the
// model or sent to the server; the panel sizes are kept in localStorage.

/** Panel sizes of the editor layout. */
export interface Layout {
  /** Outliner width (px). */
  left: number;
  /** Width of the right column: properties + UV panel (px). */
  right: number;
  /** Share of the right column's height taken by the properties panel (0..1). */
  split: number;
}

export const LAYOUT_DEFAULT: Layout = { left: 240, right: 320, split: 0.42 };
export const LAYOUT_LIMITS: { [K in keyof Layout]: [number, number] } = {
  left: [160, 560],
  right: [240, 900],
  split: [0.12, 0.88],
};
const LAYOUT_KEY = 'tsumiki.layout';

/** Clamps every size of a layout to LAYOUT_LIMITS (unknown or broken values become the defaults). */
export function clampLayout(l: Partial<Record<keyof Layout, unknown>>): Layout {
  const out = { ...LAYOUT_DEFAULT };
  for (const k of Object.keys(LAYOUT_DEFAULT) as (keyof Layout)[]) {
    const v = l[k];
    if (typeof v === 'number' && Number.isFinite(v)) {
      const [lo, hi] = LAYOUT_LIMITS[k];
      out[k] = Math.min(hi, Math.max(lo, v));
    }
  }
  return out;
}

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

  /** Changes panel sizes (clamped) and remembers them. */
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
