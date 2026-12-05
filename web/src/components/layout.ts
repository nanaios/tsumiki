// Panel sizes of the editor layout (pure functions; the state is in
// ui.svelte.ts). The right column has its own width and properties/UV split
// per mode: painting wants a large UV panel, editing wants the properties.
// The stored sizes are what the user chose; fitPanels squeezes them when the
// window is narrow (the Claude desktop app shows the editor in a side pane),
// so that the 3D view always keeps a usable share of the width.

import type { Mode } from '../lib/types';

/** Panel sizes and visibility of the editor layout (kept in localStorage). */
export interface Layout {
  /** Outliner width (px). */
  left: number;
  /** Width of the right column (properties + UV panel) in edit mode (px). */
  right: number;
  /** Width of the right column in paint mode (px). */
  rightPaint: number;
  /** Share of the right column's height taken by the properties panel in edit mode (0..1). */
  split: number;
  /** The same in paint mode (the UV panel gets the rest). */
  splitPaint: number;
  /** Whether the outliner is shown (while the sidebars are on). */
  showLeft: boolean;
  /** Whether the right column is shown (while the sidebars are on). */
  showRight: boolean;
}

type SizeKey = 'left' | 'right' | 'rightPaint' | 'split' | 'splitPaint';
type FlagKey = 'showLeft' | 'showRight';

export const LAYOUT_DEFAULT: Layout = {
  left: 240,
  right: 320,
  rightPaint: 380,
  split: 0.42,
  splitPaint: 0.2,
  showLeft: true,
  showRight: true,
};

/** Limits of the stored sizes. */
export const LAYOUT_LIMITS: { [K in SizeKey]: [number, number] } = {
  left: [160, 560],
  right: [240, 900],
  rightPaint: [240, 900],
  split: [0.08, 0.88],
  splitPaint: [0.08, 0.88],
};

/** Smallest widths the panels are squeezed to in a narrow window (px). */
export const PANEL_MIN = { left: 140, right: 220 };

/** Smallest share of the width the 3D view keeps, and its smallest width (px). */
const CENTER_SHARE = 0.36;
const CENTER_MIN = 200;

const SIZE_KEYS: SizeKey[] = ['left', 'right', 'rightPaint', 'split', 'splitPaint'];
const FLAG_KEYS: FlagKey[] = ['showLeft', 'showRight'];

/** Clamps every size of a stored layout to LAYOUT_LIMITS (unknown or broken values become the defaults). */
export function clampLayout(l: Partial<Record<keyof Layout, unknown>>): Layout {
  const out = { ...LAYOUT_DEFAULT };
  for (const k of SIZE_KEYS) {
    const v = l[k];
    if (typeof v === 'number' && Number.isFinite(v)) {
      const [lo, hi] = LAYOUT_LIMITS[k];
      out[k] = Math.min(hi, Math.max(lo, v));
    }
  }
  for (const k of FLAG_KEYS) {
    const v = l[k];
    if (typeof v === 'boolean') out[k] = v;
  }
  return out;
}

/** The keys of the right column's width and split for a mode. */
export function modeKeys(mode: Mode): { right: 'right' | 'rightPaint'; split: 'split' | 'splitPaint' } {
  return mode === 'paint' ? { right: 'rightPaint', split: 'splitPaint' } : { right: 'right', split: 'split' };
}

/**
 * The widths the side panels get in a row of `total` pixels: the stored
 * widths when they fit, else both shrunk in proportion (not below PANEL_MIN)
 * so that the 3D view keeps CENTER_SHARE of the row. null = the panel is
 * hidden (width 0).
 */
export function fitPanels(total: number, left: number | null, right: number | null): { left: number; right: number } {
  const l = left ?? 0;
  const r = right ?? 0;
  const room = Math.max(0, total - Math.max(CENTER_MIN, Math.round(total * CENTER_SHARE)));
  if (l + r <= room || l + r === 0) return { left: l, right: r };
  const scale = room / (l + r);
  return {
    left: left === null ? 0 : Math.max(PANEL_MIN.left, Math.floor(l * scale)),
    right: right === null ? 0 : Math.max(PANEL_MIN.right, Math.floor(r * scale)),
  };
}
