<script lang="ts">
  // The 2D canvas of the UV panel: the texture image (or the empty UV space
  // when the model has no texture yet) with zoom and pan, the face UV
  // rectangles, UV dragging in edit mode and painting in paint mode. Takes
  // no props; reads and drives the `editor` state.
  //
  // Mouse: wheel zooms around the pointer; the middle button pans (and the
  // right button outside paint mode, where it paints with the secondary
  // color). Edit mode: clicking a face selects its cube; dragging a
  // selected cube's faces moves its Box UV layout (whole pixels), or, with
  // per-face UVs, moves one face (its corner handles resize it; 1 UV unit,
  // Shift 0.25). The change is sent as one edit when the drag ends; Escape
  // cancels it. Paint mode paints through lib/paint.ts.
  import { onMount } from 'svelte';
  import Icon from '../components/Icon.svelte';
  import { editor } from '../lib/editor.svelte';
  import { paintBegin, paintEnd, paintMove, painting } from '../lib/paint';
  import type { Dir, Doc } from '../lib/types';
  import { drawScene, HANDLE_PX, type FaceRef, type Scene } from './draw';
  import { uvState } from './state.svelte';
  import { tr } from './strings';
  import {
    boxOffsetOps,
    cornerCursor,
    cubesTarget,
    faceKey,
    faceRects,
    faceUVOp,
    handleFace,
    hitCorner,
    hitFace,
    moveBoxOffsets,
    moveFaceUV,
    resizeFaceUV,
    sameRect,
    uvCubeIds,
    uvScale,
    type EditOp,
    type FaceRect,
    type UVOverrides,
  } from './uvedit';
  import { fitView, panBy, toWorld, wheelFactor, zoomAt, zoomPercent, type View } from './view';
  import type { Rect } from '../lib/boxuv';

  /** Pixels the pointer must move before a press on a face becomes a drag. */
  const DRAG_SLOP = 3;

  interface PanDrag {
    kind: 'pan';
    pointerId: number;
    x: number;
    y: number;
  }
  interface PaintDrag {
    kind: 'paint';
    pointerId: number;
    tex: string;
  }
  interface UVDrag {
    kind: 'box' | 'move' | 'resize';
    pointerId: number;
    doc: Doc;
    /** Pointer position at the press: screen (CSS px) and UV. */
    sx: number;
    sy: number;
    u: number;
    v: number;
    /** box: the dragged cubes' uv_offsets at the start. */
    starts: Map<string, [number, number]>;
    /** move / resize: the face and its UV at the start. */
    face: { cube: string; dir: Dir; uv: Rect } | null;
    corner: number;
    /** Requested on the first real movement (a click only selects). */
    lock: Promise<boolean> | null;
  }
  type Drag = PanDrag | PaintDrag | UVDrag;

  let host: HTMLDivElement;
  let canvas: HTMLCanvasElement;
  let width = $state(0);
  let height = $state(0);
  let dpr = $state(1);
  let view = $state<View>({ zoom: 1, panX: 0, panY: 0 });
  /** The user zoomed or panned: a resize of the panel keeps the view. */
  let userView = false;
  let fittedKey = '';
  /** The pointer in image pixels (fractional), or null outside the canvas. */
  let pointer = $state<{ x: number; y: number } | null>(null);
  let hover = $state.raw<FaceRef | null>(null);
  let cursor = $state('');
  /** UVs shown while dragging. */
  let overrides = $state.raw<UVOverrides | null>(null);
  /** A finished drag's UVs, shown until the server's update replaces doc. */
  let held = $state.raw<{ doc: Doc; overrides: UVOverrides } | null>(null);
  let drag: Drag | null = null;
  let frame = 0;

  const texId = $derived(editor.currentTexture);

  /** What the canvas shows: the image of the current texture, or the empty UV space. */
  const area = $derived.by(() => {
    void editor.texVersion;
    const doc = editor.doc;
    const buf = texId ? editor.textures.get(texId) : undefined;
    const uvW = doc?.texture_size[0] ?? 16;
    const uvH = doc?.texture_size[1] ?? 16;
    return { buf, w: buf ? buf.width : uvW, h: buf ? buf.height : uvH, uvW, uvH };
  });

  const scale = $derived(editor.doc ? uvScale(editor.doc, area.w, area.h) : ([1, 1] as [number, number]));

  // Fit the view when the texture or its size changes, and on resizes
  // until the user zooms or pans.
  $effect(() => {
    const key = `${editor.doc?.id ?? ''}|${texId}|${area.w}x${area.h}`;
    if (width <= 0 || height <= 0) return;
    if (key !== fittedKey) userView = false;
    if (key !== fittedKey || !userView) {
      fittedKey = key;
      view = fitView(width, height, area.w, area.h);
    }
  });

  // Redraw whenever anything shown changes.
  $effect(() => {
    void editor.doc;
    void editor.texVersion;
    void editor.selection;
    void editor.mode;
    void editor.showGrid;
    void editor.highlights;
    void editor.paintTool;
    void editor.brushSize;
    void texId;
    void uvState.activeCube;
    void uvState.activeDir;
    void view;
    void width;
    void height;
    void dpr;
    void hover;
    void pointer;
    void overrides;
    void held;
    requestDraw();
  });

  // A mode change or losing the lock ends what the pointer was doing.
  $effect(() => {
    const mode = editor.mode;
    const can = editor.canEdit;
    if (!drag) return;
    if (drag.kind === 'paint' && mode !== 'paint') stopPainting();
    else if ((drag.kind === 'box' || drag.kind === 'move' || drag.kind === 'resize') && (mode !== 'edit' || !can)) cancelUVDrag(false);
  });

  onMount(() => {
    const ro = new ResizeObserver(() => resize());
    ro.observe(host);
    resize();
    const wheel = (e: WheelEvent) => onWheel(e);
    canvas.addEventListener('wheel', wheel, { passive: false });
    return () => {
      ro.disconnect();
      canvas.removeEventListener('wheel', wheel);
      if (frame) cancelAnimationFrame(frame);
      frame = 0;
      if (drag?.kind === 'paint') stopPainting();
      else if (drag && drag.kind !== 'pan') cancelUVDrag(false);
      window.removeEventListener('keydown', onDragKey, true);
    };
  });

  function resize(): void {
    width = Math.max(0, Math.floor(host.clientWidth));
    height = Math.max(0, Math.floor(host.clientHeight));
    dpr = Math.min(window.devicePixelRatio || 1, 3);
  }

  // ---- drawing ------------------------------------------------------------------

  function requestDraw(): void {
    if (frame) return;
    frame = requestAnimationFrame(draw);
  }

  function draw(): void {
    frame = 0;
    if (!canvas || width <= 0 || height <= 0) return;
    const d = Math.min(window.devicePixelRatio || 1, 3);
    if (d !== dpr) {
      dpr = d; // the effect draws again
      return;
    }
    const bw = Math.round(width * dpr);
    const bh = Math.round(height * dpr);
    if (canvas.width !== bw || canvas.height !== bh) {
      canvas.width = bw;
      canvas.height = bh;
    }
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    drawScene(ctx, dpr, scene());
  }

  /** The UVs shown instead of the document's: the drag's, or a finished drag's until the update arrives. */
  function shownOverrides(): UVOverrides | undefined {
    if (drag && drag.kind !== 'pan' && drag.kind !== 'paint') return overrides ?? undefined;
    if (held && held.doc === editor.doc) return held.overrides;
    return undefined;
  }

  /** The cubes the panel edits (selected, or in selected groups). */
  function selectedCubes(doc: Doc): Set<string> {
    return new Set(uvCubeIds(doc, editor.selection));
  }

  /** The face with resize handles (per-face UV, edit mode). */
  function activeFace(doc: Doc, selected: ReadonlySet<string>): FaceRef | null {
    return handleFace(doc, selected, uvState.activeCube, uvState.activeDir);
  }

  function highlightedCubes(doc: Doc | null): Set<string> {
    const out = new Set<string>();
    if (!doc) return out;
    const now = performance.now();
    for (const [id, until] of Object.entries(editor.highlights)) if (until > now && doc.cubes[id]) out.add(id);
    return out;
  }

  function brushSize(): number {
    return editor.paintTool === 'pen' || editor.paintTool === 'eraser' ? Math.max(1, Math.floor(editor.brushSize)) : 1;
  }

  function scene(): Scene {
    const doc = editor.doc;
    const paintMode = editor.mode === 'paint';
    const selected = doc ? selectedCubes(doc) : new Set<string>();
    const rects: FaceRect[] = doc ? faceRects(doc, selected, shownOverrides()) : [];
    const p = pointer;
    return {
      width,
      height,
      view,
      image: area.buf ? area.buf.canvas() : null,
      areaW: area.w,
      areaH: area.h,
      scaleX: scale[0],
      scaleY: scale[1],
      uvW: area.uvW,
      uvH: area.uvH,
      showGrid: editor.showGrid,
      rects,
      texture: texId,
      faint: paintMode,
      handles: !paintMode && doc ? activeFace(doc, selected) : null,
      hover: paintMode ? null : hover,
      highlighted: highlightedCubes(doc),
      brush: paintMode && p && area.buf ? { x: Math.floor(p.x), y: Math.floor(p.y), size: brushSize() } : null,
    };
  }

  // ---- coordinates -----------------------------------------------------------------

  function local(e: MouseEvent): [number, number] {
    const r = canvas.getBoundingClientRect();
    return [e.clientX - r.left, e.clientY - r.top];
  }

  /** Screen (CSS px) -> UV space. */
  function toUV(sx: number, sy: number): [number, number] {
    const [wx, wy] = toWorld(view, sx, sy);
    return [wx / scale[0], wy / scale[1]];
  }

  /** A distance of px screen pixels in UV units on each axis. */
  function uvTolerance(px: number): [number, number] {
    return [px / (view.zoom * scale[0]), px / (view.zoom * scale[1])];
  }

  // ---- pointer ------------------------------------------------------------------------

  function capture(id: number): void {
    try {
      canvas.setPointerCapture(id);
    } catch {
      // The pointer is gone already; pointerup ends the action.
    }
  }

  function release(id: number): void {
    try {
      if (canvas.hasPointerCapture(id)) canvas.releasePointerCapture(id);
    } catch {
      // ignore
    }
  }

  function onPointerDown(e: PointerEvent): void {
    if (drag) return;
    const [sx, sy] = local(e);
    const paintMode = editor.mode === 'paint';
    if (e.button === 1 || (e.button === 2 && !paintMode)) {
      drag = { kind: 'pan', pointerId: e.pointerId, x: sx, y: sy };
      cursor = 'grabbing';
      capture(e.pointerId);
      e.preventDefault();
      return;
    }
    const doc = editor.doc;
    if (!doc) return;
    if (paintMode) {
      if (e.button !== 0 && e.button !== 2) return;
      const tex = texId;
      if (!tex || !editor.textures.get(tex)) return;
      const [wx, wy] = toWorld(view, sx, sy);
      paintBegin({ tex, x: wx, y: wy }, { button: e.button, shift: e.shiftKey, alt: e.altKey, ctrl: e.ctrlKey || e.metaKey });
      if (painting()) {
        drag = { kind: 'paint', pointerId: e.pointerId, tex };
        capture(e.pointerId);
        e.preventDefault();
      }
      return;
    }
    if (e.button === 0) pressUV(e, sx, sy, doc);
  }

  /** Edit mode: a press on the UV layout selects and may start a UV drag. */
  function pressUV(e: PointerEvent, sx: number, sy: number, doc: Doc): void {
    const [u, v] = toUV(sx, sy);
    const selected = selectedCubes(doc);
    const rects = faceRects(doc, selected);
    const ctrl = e.ctrlKey || e.metaKey;

    // Resize handles of the active face (per-face UV).
    const active = activeFace(doc, selected);
    if (active && !ctrl && !e.shiftKey) {
      const r = rects.find((x) => x.cube === active.cube && x.dir === active.dir);
      const [tu, tv] = uvTolerance(HANDLE_PX / 2 + 2);
      const corner = r ? hitCorner(r.uv, u, v, tu, tv) : -1;
      if (r && corner >= 0) {
        if (editor.canEdit) startUVDrag(e, sx, sy, u, v, doc, 'resize', new Map(), { cube: r.cube, dir: r.dir, uv: r.uv }, corner);
        return;
      }
    }

    const [pu, pv] = uvTolerance(2);
    const hit = hitFace(rects, u, v, pu, pv);
    if (!hit) return; // empty space keeps the selection
    if (ctrl) {
      editor.select([hit.cube], 'toggle');
      return;
    }
    if (!hit.selected) editor.select([hit.cube], e.shiftKey ? 'add' : 'set');
    uvState.activeCube = hit.cube;
    uvState.activeDir = hit.dir;
    if (!editor.canEdit) return;
    const ids = uvCubeIds(doc, editor.selection);
    if (!ids.includes(hit.cube)) return;
    if (doc.uv_mode === 'box') {
      const starts = new Map<string, [number, number]>();
      for (const id of ids) starts.set(id, [doc.cubes[id].uv_offset[0], doc.cubes[id].uv_offset[1]]);
      startUVDrag(e, sx, sy, u, v, doc, 'box', starts, null, -1);
    } else {
      startUVDrag(e, sx, sy, u, v, doc, 'move', new Map(), { cube: hit.cube, dir: hit.dir, uv: hit.uv }, -1);
    }
  }

  function startUVDrag(
    e: PointerEvent,
    sx: number,
    sy: number,
    u: number,
    v: number,
    doc: Doc,
    kind: UVDrag['kind'],
    starts: Map<string, [number, number]>,
    face: UVDrag['face'],
    corner: number,
  ): void {
    drag = { kind, pointerId: e.pointerId, doc, sx, sy, u, v, starts, face, corner, lock: null };
    capture(e.pointerId);
    window.addEventListener('keydown', onDragKey, true);
    e.preventDefault();
  }

  function onPointerMove(e: PointerEvent): void {
    const [sx, sy] = local(e);
    const [wx, wy] = toWorld(view, sx, sy);
    pointer = { x: wx, y: wy };
    const d = drag;
    if (!d) {
      if (e.buttons === 0) hoverAt(sx, sy);
      return;
    }
    if (e.pointerId !== d.pointerId) return;
    switch (d.kind) {
      case 'pan':
        view = panBy(view, sx - d.x, sy - d.y);
        d.x = sx;
        d.y = sy;
        userView = true;
        return;
      case 'paint':
        paintMove({ tex: d.tex, x: wx, y: wy });
        if (!painting()) stopPainting();
        return;
      default:
        moveUVDrag(d, e, sx, sy);
    }
  }

  function moveUVDrag(d: UVDrag, e: PointerEvent, sx: number, sy: number): void {
    if (!d.lock) {
      if (Math.hypot(sx - d.sx, sy - d.sy) < DRAG_SLOP) return;
      const lock = editor.acquireLock();
      d.lock = lock;
      void lock.then((ok) => {
        if (!ok && drag === d) cancelUVDrag(true);
      });
    }
    const [u, v] = toUV(sx, sy);
    const du = u - d.u;
    const dv = v - d.v;
    const step = e.shiftKey ? 0.25 : 1;
    const size = d.doc.texture_size;
    if (d.kind === 'box') {
      overrides = { offsets: moveBoxOffsets(d.doc, d.starts, du, dv) };
    } else if (d.face) {
      const uv = d.kind === 'move' ? moveFaceUV(d.face.uv, du, dv, step, size) : resizeFaceUV(d.face.uv, d.corner, du, dv, step, size);
      overrides = { faces: new Map([[faceKey(d.face.cube, d.face.dir), uv]]) };
      cursor = d.kind === 'move' ? 'move' : cornerCursor(uv, d.corner);
    }
    editor.touch();
  }

  function onPointerUp(e: PointerEvent): void {
    const d = drag;
    if (!d || e.pointerId !== d.pointerId) return;
    release(d.pointerId);
    switch (d.kind) {
      case 'pan':
        drag = null;
        cursor = '';
        break;
      case 'paint':
        stopPainting();
        break;
      default:
        void endUVDrag(d);
    }
  }

  function onLostCapture(e: PointerEvent): void {
    const d = drag;
    if (!d || e.pointerId !== d.pointerId) return;
    if (d.kind === 'pan') {
      drag = null;
      cursor = '';
    } else if (d.kind === 'paint') stopPainting();
    else void endUVDrag(d);
  }

  function onPointerLeave(): void {
    if (drag) return;
    pointer = null;
    hover = null;
    cursor = '';
  }

  function stopPainting(): void {
    const d = drag;
    if (!d || d.kind !== 'paint') return;
    drag = null;
    release(d.pointerId);
    if (painting()) paintEnd();
  }

  /** Ends a UV drag and sends its change as one edit. */
  async function endUVDrag(d: UVDrag): Promise<void> {
    if (drag !== d) return;
    drag = null;
    window.removeEventListener('keydown', onDragKey, true);
    const ov = overrides;
    overrides = null;
    if (!d.lock || !ov) return;
    let ops: EditOp[] = [];
    let label = '';
    if (d.kind === 'box' && ov.offsets) {
      ops = boxOffsetOps(d.doc, ov.offsets);
      label = tr('label.moveUV', { target: cubesTarget(ops.map((o) => String(o.id))) });
    } else if (d.face && ov.faces) {
      const uv = ov.faces.get(faceKey(d.face.cube, d.face.dir));
      if (uv && !sameRect(uv, d.face.uv)) ops = [faceUVOp(d.face.cube, d.face.dir, uv)];
      label = tr(d.kind === 'move' ? 'label.moveUV' : 'label.resizeUV', { target: `${d.face.cube} ${d.face.dir}` });
    }
    if (ops.length === 0 || !editor.doc) return;
    // Keep showing the result until the server's update arrives.
    const shown = { doc: editor.doc, overrides: ov };
    held = shown;
    const ok = await d.lock;
    if (ok) await editor.sendEdit(ops, label);
    else editor.notify(tr('uv.lockFailed'), 'error');
    if (held === shown) held = null;
  }

  /** Drops a UV drag and its preview (Escape, the lock refused, a mode change). */
  function cancelUVDrag(lockFailed: boolean): void {
    const d = drag;
    if (!d || d.kind === 'pan' || d.kind === 'paint') return;
    drag = null;
    window.removeEventListener('keydown', onDragKey, true);
    release(d.pointerId);
    overrides = null;
    cursor = '';
    if (lockFailed) editor.notify(tr('uv.lockFailed'), 'error');
  }

  function onDragKey(e: KeyboardEvent): void {
    if (e.key !== 'Escape' || !drag || drag.kind === 'pan' || drag.kind === 'paint') return;
    e.preventDefault();
    e.stopPropagation();
    cancelUVDrag(false);
  }

  /** Hover feedback in edit mode: the face under the pointer and the cursor. */
  function hoverAt(sx: number, sy: number): void {
    const doc = editor.doc;
    if (!doc || editor.mode === 'paint') {
      hover = null;
      cursor = editor.mode === 'paint' && area.buf ? 'crosshair' : '';
      return;
    }
    const [u, v] = toUV(sx, sy);
    const selected = selectedCubes(doc);
    const rects = faceRects(doc, selected, shownOverrides());
    const active = activeFace(doc, selected);
    if (active && editor.canEdit) {
      const r = rects.find((x) => x.cube === active.cube && x.dir === active.dir);
      const [tu, tv] = uvTolerance(HANDLE_PX / 2 + 2);
      const corner = r ? hitCorner(r.uv, u, v, tu, tv) : -1;
      if (r && corner >= 0) {
        hover = active;
        cursor = cornerCursor(r.uv, corner);
        return;
      }
    }
    const [pu, pv] = uvTolerance(2);
    const hit = hitFace(rects, u, v, pu, pv);
    const next = hit ? { cube: hit.cube, dir: hit.dir } : null;
    if (next?.cube !== hover?.cube || next?.dir !== hover?.dir) hover = next;
    cursor = hit ? (hit.selected && editor.canEdit ? 'move' : 'pointer') : '';
  }

  function onWheel(e: WheelEvent): void {
    e.preventDefault();
    const [sx, sy] = local(e);
    view = zoomAt(view, sx, sy, wheelFactor(e.deltaY, e.deltaMode));
    userView = true;
  }

  function fit(): void {
    userView = false;
    view = fitView(width, height, area.w, area.h);
  }

  // ---- status line ----------------------------------------------------------------------

  const status = $derived.by(() => {
    const p = pointer;
    if (!p || !editor.doc) return '';
    if (editor.mode === 'paint') {
      const x = Math.floor(p.x);
      const y = Math.floor(p.y);
      return x >= 0 && y >= 0 && x < area.w && y < area.h ? `${x}, ${y}` : '';
    }
    const u = p.x / scale[0];
    const v = p.y / scale[1];
    const r = (n: number) => String(Math.round(n * 100) / 100);
    return `${r(u)}, ${r(v)}`;
  });

  /** The image size, and the UV space when it differs (or there is no image). */
  const sizes = $derived.by(() => {
    const parts: string[] = [];
    if (area.buf) parts.push(tr('view.imageSize', { w: area.w, h: area.h }));
    if (!area.buf || area.uvW !== area.w || area.uvH !== area.h) parts.push(tr('view.uvSpace', { w: area.uvW, h: area.uvH }));
    return parts.join(' · ');
  });
</script>

<div class="uv-canvas" bind:this={host}>
  <canvas
    bind:this={canvas}
    style:cursor
    aria-label={editor.mode === 'paint' ? tr('view.hintPaint') : tr('view.hintEdit')}
    onpointerdown={onPointerDown}
    onpointermove={onPointerMove}
    onpointerup={onPointerUp}
    onpointercancel={onPointerUp}
    onlostpointercapture={onLostCapture}
    onpointerleave={onPointerLeave}
    oncontextmenu={(e) => e.preventDefault()}
  ></canvas>
  <div class="corner">
    <span class="zoom mono">{zoomPercent(view.zoom)}</span>
    <button type="button" class="icon-btn small" title={tr('view.fit')} aria-label={tr('view.fit')} onclick={fit}>
      <Icon name="fit" size={14} />
    </button>
  </div>
  <div class="status">
    {#if status}<span class="mono">{status}</span>{/if}
    <span class="dim mono">{sizes}</span>
    {#if !pointer}<span class="dim hint">{editor.mode === 'paint' ? tr('view.hintPaint') : tr('view.hintEdit')}</span>{/if}
  </div>
</div>

<style>
  .uv-canvas {
    position: absolute;
    inset: 0;
    overflow: hidden;
    background: #1a1b1f;
  }
  canvas {
    display: block;
    width: 100%;
    height: 100%;
    touch-action: none;
    outline: none;
  }
  .corner {
    position: absolute;
    top: 4px;
    right: 4px;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 1px 2px 1px 6px;
    background: rgba(30, 31, 36, 0.8);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  .zoom {
    font-size: 11px;
    color: var(--text-dim);
  }
  .status {
    position: absolute;
    left: 4px;
    right: 4px;
    bottom: 4px;
    display: flex;
    gap: 8px;
    width: fit-content;
    max-width: calc(100% - 8px);
    padding: 1px 6px;
    overflow: hidden;
    font-size: 11px;
    white-space: nowrap;
    pointer-events: none;
    background: rgba(30, 31, 36, 0.75);
    border-radius: var(--radius);
  }
  .hint {
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--fs-sm);
  }
</style>
