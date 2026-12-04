<script lang="ts">
  // A draggable border between two panels (the WAI-ARIA window splitter):
  // drag it with the mouse, or focus it and press the arrow keys (Shift for
  // bigger steps). The parent clamps and stores the value (ui.setLayout).
  interface Props {
    /** "vertical": a bar between two columns (moves left/right); "horizontal": between two rows. */
    orientation: 'vertical' | 'horizontal';
    label: string;
    value: number;
    min: number;
    max: number;
    /** Change of the value per pixel the pointer moves right / down (negative for a panel on the right). */
    perPixel: number;
    /** Change of the value per arrow key press. */
    step: number;
    onchange: (v: number) => void;
  }

  let { orientation, label, value, min, max, perPixel, step, onchange }: Props = $props();

  let dragging = $state(false);

  function onpointerdown(e: PointerEvent & { currentTarget: HTMLDivElement }): void {
    if (e.button !== 0) return;
    e.preventDefault();
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    const vertical = orientation === 'vertical';
    const start = vertical ? e.clientX : e.clientY;
    const startValue = value;
    const factor = perPixel;
    dragging = true;
    const move = (ev: PointerEvent) => onchange(startValue + ((vertical ? ev.clientX : ev.clientY) - start) * factor);
    const up = () => {
      dragging = false;
      el.removeEventListener('pointermove', move);
      el.removeEventListener('pointerup', up);
      el.removeEventListener('pointercancel', up);
    };
    el.addEventListener('pointermove', move);
    el.addEventListener('pointerup', up);
    el.addEventListener('pointercancel', up);
  }

  function onkeydown(e: KeyboardEvent): void {
    const keys = orientation === 'vertical' ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown'];
    const i = keys.indexOf(e.key);
    if (i < 0) return;
    e.preventDefault();
    const dir = (i === 0 ? -1 : 1) * Math.sign(perPixel);
    onchange(value + dir * step * (e.shiftKey ? 4 : 1));
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (a focusable separator is the WAI-ARIA window splitter widget) -->
<div
  class="splitter {orientation}"
  class:dragging
  role="separator"
  aria-orientation={orientation}
  aria-label={label}
  aria-valuenow={Math.round(value * 100) / 100}
  aria-valuemin={min}
  aria-valuemax={max}
  tabindex="0"
  {onpointerdown}
  {onkeydown}
></div>

<style>
  .splitter {
    position: relative;
    flex: none;
    z-index: 2;
    background: var(--border);
    touch-action: none;
  }
  .splitter.vertical {
    width: 1px;
    cursor: col-resize;
  }
  .splitter.horizontal {
    height: 1px;
    cursor: row-resize;
  }
  /* A wider grab area than the 1px line. */
  .splitter::after {
    content: '';
    position: absolute;
  }
  .vertical::after {
    inset: 0 -3px;
  }
  .horizontal::after {
    inset: -3px 0;
  }
  .splitter:hover,
  .splitter.dragging,
  .splitter:focus-visible {
    background: var(--accent);
    outline: none;
  }
</style>
