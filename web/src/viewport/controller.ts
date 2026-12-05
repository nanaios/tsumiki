// The 3D viewport's engine behind Viewport.svelte: the WebGL renderer, the
// scene (stage, model, gizmo), the cameras, and the pointer handling:
//
//   - left drag orbits, right drag pans, the wheel zooms, Shift+left drag
//     zooms (OrbitControls, camera.ts);
//   - a click (no drag) selects the cube under the pointer: Ctrl/Cmd
//     toggles, Shift adds, a click on empty space clears the selection;
//   - edit mode: dragging a gizmo handle moves, resizes, rotates or moves the
//     pivot of the selection. The drag takes the lock first
//     (editor.acquireLock), previews locally (preview.ts; editor.doc is never
//     changed), and sends ONE `set` batch when it ends; Escape cancels;
//   - paint mode: pressing on a textured face paints through lib/paint.ts
//     (painting wins over orbiting there); elsewhere the drag orbits.
//
// The scene is drawn on demand: a frame is requested whenever something
// changes, and frames keep coming only while Claude's highlights fade.

import * as THREE from 'three';
import { editor, HIGHLIGHT_MS } from '../lib/editor.svelte';
import { brushOffset, paintBegin, paintCancel, paintEnd, paintMove, painting, type PixelPos } from '../lib/paint';
import type { Doc, ViewCommand } from '../lib/types';
import { CameraRig } from './camera';
import {
  allowedAxes,
  clampMoveDelta,
  cubesOf,
  editLabel,
  moveOps,
  opTargets,
  pivotOps,
  resizeOps,
  rotateOps,
  rotationTargets,
  selectedCubes,
  topLevel,
  type EditKind,
  type SetOp,
} from './editops';
import { Gizmo, GIZMO_PX, type Handle, type Placement } from './gizmo';
import { COLORS, Materials } from './materials';
import { angleStep, axisParam, DEG, faceRectPixels, gimbalAxes, moveStep, perpendicular, presetDirection, ringAngle, snap, uvToPixel, worldPerPixel } from './math';
import { faceTextureId } from './meshdata';
import { ModelView, type Hit, type PixelRect, type ViewState } from './modelview';
import { previewDoc } from './preview';
import { Stage } from './stage';
import { tr } from './strings';
import type { Vec3 } from '../lib/types';

/** A pointer that moved less than this many pixels between down and up made a click. */
const CLICK_SLOP = 4;

/** A gizmo drag in progress. */
interface Drag {
  kind: EditKind;
  handle: Handle;
  ids: string[];
  /** The document when the drag started; the operations are computed against it. */
  doc: Doc;
  /** doc with the current operations applied (what is drawn). */
  preview: Doc;
  /** Axis line (move, pivot, resize) or ring center (rotate), world. */
  origin: THREE.Vector3;
  axis: THREE.Vector3;
  /** Ring reference direction (rotate). */
  ref: THREE.Vector3;
  /** Axis parameter (or ring angle) at the start. */
  start: number;
  /** Rotate: the last ring angle and the accumulated turn (radians). */
  last: number;
  turned: number;
  ops: SetOp[];
  lock: Promise<boolean>;
  pointerId: number;
}

/** A pointer press that may become a click or an orbit. */
interface Press {
  x: number;
  y: number;
  button: number;
  ctrl: boolean;
  shift: boolean;
  moved: boolean;
}

export interface ControllerEvents {
  /** The WebGL context was lost (true) or restored (false). */
  contextLost(lost: boolean): void;
}

export class ViewportController {
  private readonly renderer: THREE.WebGLRenderer;
  private readonly scene = new THREE.Scene();
  private readonly rig: CameraRig;
  private readonly stage = new Stage();
  private readonly materials = new Materials();
  private readonly view: ModelView;
  private readonly gizmo = new Gizmo();
  private readonly raycaster = new THREE.Raycaster();
  private readonly pointer = new THREE.Vector2();
  private width = 1;
  private height = 1;
  private dpr = 0;
  private frame = 0;
  private disposed = false;
  private framedDoc = '';
  private drag: Drag | null = null;
  /** A finished drag's preview, shown until the server answers (while editor.doc is still base). */
  private held: { base: Doc; doc: Doc } | null = null;
  private press: Press | null = null;
  private painting = false;
  private hover = '';
  private refusalKey = '';
  private readonly cleanup: (() => void)[] = [];

  constructor(
    private readonly host: HTMLElement,
    private readonly canvas: HTMLCanvasElement,
    private readonly events: ControllerEvents,
  ) {
    // Throws when WebGL2 is not available (the component shows a message).
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true });
    this.scene.background = new THREE.Color(COLORS.background);
    this.view = new ModelView(this.materials);
    this.scene.add(this.stage.root, this.view.root, this.gizmo.root);
    this.rig = new CameraRig(canvas);
    this.rig.controls.addEventListener('change', () => this.requestRender());
    this.raycaster.params.Line = { threshold: 0 };

    const ro = new ResizeObserver(() => this.resize());
    ro.observe(host);
    this.cleanup.push(() => ro.disconnect());
    this.resize();

    this.listen<PointerEvent>(host, 'pointerdown', (e) => this.onPointerDown(e), true);
    this.listen<PointerEvent>(canvas, 'pointermove', (e) => this.onPointerMove(e));
    this.listen(canvas, 'pointerleave', () => this.onPointerLeave());
    this.listen<PointerEvent>(window, 'pointerup', (e) => this.onPointerUp(e), true);
    this.listen<PointerEvent>(canvas, 'pointercancel', (e) => this.onPointerUp(e));
    this.listen<PointerEvent>(canvas, 'lostpointercapture', (e) => this.onLostCapture(e));
    this.listen(canvas, 'webglcontextlost', () => this.events.contextLost(true));
    this.listen(canvas, 'webglcontextrestored', () => {
      this.events.contextLost(false);
      this.requestRender();
    });
    this.cleanup.push(editor.onViewCommand((c) => this.onViewCommand(c)));
  }

  private listen<E extends Event>(target: EventTarget, type: string, fn: (e: E) => void, capture = false): void {
    const h = fn as EventListener;
    target.addEventListener(type, h, capture);
    this.cleanup.push(() => target.removeEventListener(type, h, capture));
  }

  // ---- state -> scene ----------------------------------------------------------

  /** The document drawn: a drag's preview, a held preview, or the editor's document. */
  private shownDoc(): Doc | null {
    if (this.drag) return this.drag.preview;
    const doc = editor.doc;
    if (this.held && this.held.base === doc) return this.held.doc;
    this.held = null;
    return doc;
  }

  private viewState(): ViewState {
    return {
      display: editor.display,
      mode: editor.mode,
      selection: editor.selection,
      isolated: editor.isolated,
      pixelGrid: editor.mode === 'paint' && editor.showGrid,
      hover: editor.mode === 'edit' ? this.hover : '',
    };
  }

  /**
   * Brings the scene up to date with the editor (document, textures,
   * display, selection, isolation, mode). Viewport.svelte calls it from an
   * effect, so every editor field read here is tracked.
   */
  refresh(): void {
    if (this.disposed) return;
    const doc = editor.doc;
    if (doc) this.stage.setKind(doc.kind);
    this.materials.sync(doc, editor.textures);
    this.view.sync(this.shownDoc(), this.viewState());
    if (doc && this.framedDoc !== doc.id) {
      this.framedDoc = doc.id;
      this.frameInitial();
    }
    if (this.drag && !editor.canEdit) this.cancelDrag(false);
    if (this.painting && editor.mode !== 'paint') this.stopPainting(true);
    if (editor.mode !== 'paint') this.view.setCursor(null, null);
    this.checkRotateRefusal();
    this.requestRender();
  }

  /** The textures' pixels changed (editor.texVersion). */
  refreshTextures(): void {
    if (this.disposed) return;
    if (this.materials.sync(editor.doc, editor.textures)) this.view.refreshMaterials();
    this.requestRender();
  }

  /** Tells the user once per selection why the rotate tool shows no handles. */
  private checkRotateRefusal(): void {
    const doc = editor.doc;
    let key = '';
    let refusal: ReturnType<typeof rotationTargets>['refusal'] = null;
    if (doc && editor.mode === 'edit' && editor.editTool === 'rotate' && editor.canEdit && editor.selection.length > 0) {
      refusal = rotationTargets(doc, editor.selection).refusal;
      if (refusal) key = `${refusal}|${editor.selection.join(',')}`;
    }
    if (key && refusal && key !== this.refusalKey) editor.notify(tr(refusal), 'info');
    this.refusalKey = key;
  }

  // ---- rendering ---------------------------------------------------------------

  requestRender(): void {
    if (this.frame || this.disposed) return;
    this.frame = requestAnimationFrame(() => this.render());
  }

  private render(): void {
    this.frame = 0;
    if (this.disposed) return;
    if (Math.min(window.devicePixelRatio || 1, 2) !== this.dpr) this.resize();
    const fading = this.view.updateHighlights(performance.now(), editor.highlights, HIGHLIGHT_MS);
    this.placeGizmo();
    this.renderer.render(this.scene, this.rig.camera);
    if (fading) this.requestRender();
  }

  /** Follows the size of the host element and the device pixel ratio (browser zoom, moving to another screen). */
  private resize(): void {
    const w = Math.max(1, Math.floor(this.host.clientWidth));
    const h = Math.max(1, Math.floor(this.host.clientHeight));
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    if (w === this.width && h === this.height && dpr === this.dpr) return;
    this.width = w;
    this.height = h;
    this.dpr = dpr;
    this.renderer.setPixelRatio(dpr);
    this.renderer.setSize(w, h, false);
    this.rig.setSize(w, h);
    this.requestRender();
  }

  // ---- camera ------------------------------------------------------------------

  private onViewCommand(c: ViewCommand): void {
    switch (c.type) {
      case 'preset':
        if (c.preset === 'initial') this.frameInitial();
        else this.rig.turn(presetDirection(c.preset));
        break;
      case 'toggle_projection':
        this.rig.toggleProjection();
        break;
      case 'focus_selection': {
        const doc = this.view.current;
        const box = doc ? this.view.bounds(cubesOf(doc, editor.selection)) : null;
        if (box) this.rig.frame(box);
        break;
      }
    }
    this.requestRender();
  }

  /** The front-right view from above, framing the whole model. */
  private frameInitial(): void {
    const doc = this.view.current;
    let box = this.view.bounds();
    if (!box) {
      // An empty model: frame one block where its parts will go.
      box = doc?.kind === 'entity' ? new THREE.Box3(new THREE.Vector3(-8, 0, -8), new THREE.Vector3(8, 16, 8)) : new THREE.Box3(new THREE.Vector3(0, 0, 0), new THREE.Vector3(16, 16, 16));
    }
    this.rig.frame(box, presetDirection('initial'));
  }

  // ---- picking -----------------------------------------------------------------

  /** Points the raycaster through a client position. */
  private aim(clientX: number, clientY: number): THREE.Raycaster {
    const r = this.canvas.getBoundingClientRect();
    this.pointer.set(((clientX - r.left) / Math.max(r.width, 1)) * 2 - 1, -((clientY - r.top) / Math.max(r.height, 1)) * 2 + 1);
    this.raycaster.setFromCamera(this.pointer, this.rig.camera);
    return this.raycaster;
  }

  private rayVecs(): { o: Vec3; d: Vec3 } {
    const { origin, direction } = this.raycaster.ray;
    return { o: [origin.x, origin.y, origin.z], d: [direction.x, direction.y, direction.z] };
  }

  /** The texture pixel under a hit, or null when the face shows no texture. */
  private pixelAt(hit: Hit | null): PixelPos | null {
    const doc = this.view.current;
    if (!hit || !hit.uv || !doc) return null;
    const face = doc.cubes[hit.cube]?.faces[hit.dir];
    if (!face) return null;
    const tex = faceTextureId(doc, face);
    const buf = tex ? editor.textures.get(tex) : undefined;
    if (!buf) return null;
    const rect = faceRectPixels(face.uv, doc.texture_size, buf.width, buf.height);
    const p = uvToPixel(hit.uv[0], hit.uv[1], buf.width, buf.height, rect);
    return p ? { tex, x: p.x, y: p.y } : null;
  }

  // ---- pointer -----------------------------------------------------------------

  private onPointerDown(e: PointerEvent): void {
    if (e.target !== this.canvas || this.drag || this.painting) return;
    this.aim(e.clientX, e.clientY);
    this.press = null;

    if (editor.mode === 'edit' && e.button === 0) {
      const handle = this.gizmo.pick(this.raycaster);
      if (handle) {
        this.startDrag(handle, e);
        return;
      }
    }
    if (editor.mode === 'paint' && (e.button === 0 || e.button === 2)) {
      const hit = this.view.pick(this.raycaster);
      const pos = this.pixelAt(hit);
      if (pos) {
        paintBegin(pos, { button: e.button, shift: e.shiftKey, alt: e.altKey, ctrl: e.ctrlKey || e.metaKey });
        if (painting()) {
          this.painting = true;
          this.rig.controls.enabled = false;
          this.capture(e.pointerId);
          this.requestRender();
          return;
        }
      } else if (hit && editor.canEdit && e.button === 0) {
        editor.notify(tr('noFaceTexture'), 'info');
      }
    }
    // Orbit, pan or zoom (OrbitControls), or a click that selects.
    this.rig.controls.enabled = true;
    this.rig.setLeftButton(e.button === 0 && e.shiftKey);
    this.press = { x: e.clientX, y: e.clientY, button: e.button, ctrl: e.ctrlKey || e.metaKey, shift: e.shiftKey, moved: false };
  }

  private onPointerMove(e: PointerEvent): void {
    if (this.drag) {
      if (e.pointerId === this.drag.pointerId) this.moveDrag(e);
      return;
    }
    if (this.painting) {
      this.aim(e.clientX, e.clientY);
      const hit = this.view.pick(this.raycaster);
      paintMove(this.pixelAt(hit));
      this.showCursor(hit);
      if (!painting()) this.stopPainting(false);
      return;
    }
    if (this.press) {
      if (Math.hypot(e.clientX - this.press.x, e.clientY - this.press.y) > CLICK_SLOP) this.press.moved = true;
      return;
    }
    if (e.buttons !== 0) return;
    this.hoverAt(e);
  }

  /** Hover feedback: gizmo handles and cubes (edit mode), the brush (paint mode). */
  private hoverAt(e: PointerEvent): void {
    this.aim(e.clientX, e.clientY);
    let cursor = '';
    if (editor.mode === 'edit') {
      const handle = this.gizmo.pick(this.raycaster);
      if (this.gizmo.setHover(handle)) this.requestRender();
      const hit = handle ? null : this.view.pick(this.raycaster);
      this.setHover(hit ? hit.cube : '');
      if (handle) cursor = 'pointer';
    } else {
      const hit = this.view.pick(this.raycaster);
      if (this.showCursor(hit)) cursor = 'crosshair';
    }
    this.canvas.style.cursor = cursor;
  }

  private setHover(id: string): void {
    if (id === this.hover) return;
    this.hover = id;
    this.view.setHover(editor.mode === 'edit' ? id : '');
    this.requestRender();
  }

  /** Shows the brush outline on the face under the pointer (paint mode). Returns whether it is shown. */
  private showCursor(hit: Hit | null): boolean {
    const pos = editor.mode === 'paint' ? this.pixelAt(hit) : null;
    let rect: PixelRect | null = null;
    if (pos) {
      const brush = editor.paintTool === 'pen' || editor.paintTool === 'eraser' ? Math.max(1, Math.floor(editor.brushSize)) : 1;
      const x0 = pos.x - (brush > 1 ? brushOffset(brush) : 0);
      const y0 = pos.y - (brush > 1 ? brushOffset(brush) : 0);
      rect = { x0, y0, x1: x0 + brush, y1: y0 + brush };
    }
    const changed = this.view.setCursor(pos ? hit : null, rect);
    if (changed || pos) this.requestRender();
    return pos !== null;
  }

  private onPointerLeave(): void {
    if (this.drag || this.painting) return;
    this.setHover('');
    if (this.gizmo.setHover(null)) this.requestRender();
    if (this.view.setCursor(null, null)) this.requestRender();
    this.canvas.style.cursor = '';
  }

  private onPointerUp(e: PointerEvent): void {
    if (this.drag) {
      if (e.pointerId === this.drag.pointerId) void this.endDrag();
      return;
    }
    if (this.painting) {
      this.stopPainting(false);
      return;
    }
    const p = this.press;
    this.press = null;
    this.rig.setLeftButton(false);
    if (!p || p.moved || e.button !== p.button || e.button !== 0) return;
    if (e.target !== this.canvas) return;
    this.aim(e.clientX, e.clientY);
    const hit = this.view.pick(this.raycaster);
    if (hit) editor.select([hit.cube], p.ctrl ? 'toggle' : p.shift ? 'add' : 'set');
    else if (!p.ctrl && !p.shift && editor.selection.length > 0) editor.select([]);
  }

  private onLostCapture(e: PointerEvent): void {
    if (this.drag && e.pointerId === this.drag.pointerId) void this.endDrag();
    else if (this.painting) this.stopPainting(false);
  }

  private capture(pointerId: number): void {
    try {
      this.canvas.setPointerCapture(pointerId);
    } catch {
      // The pointer is already gone; the up event still ends the action.
    }
  }

  private release(pointerId: number): void {
    try {
      if (this.canvas.hasPointerCapture(pointerId)) this.canvas.releasePointerCapture(pointerId);
    } catch {
      // ignore
    }
  }

  /** Ends the stroke (cancel: drop it without sending). */
  private stopPainting(cancel: boolean): void {
    if (!this.painting) return;
    this.painting = false;
    if (cancel) paintCancel();
    else paintEnd();
    this.rig.controls.enabled = true;
    this.requestRender();
  }

  // ---- gizmo -------------------------------------------------------------------

  /** What the gizmo works on now: the edit tool's kind and its target parts. */
  private gizmoTargets(): { kind: EditKind; ids: string[] } | null {
    const doc = editor.doc;
    if (!doc || editor.mode !== 'edit' || !editor.canEdit) return null;
    const sel = editor.selection.filter((id) => doc.cubes[id] || doc.groups[id]);
    if (sel.length === 0) return null;
    let ids: string[];
    switch (editor.editTool) {
      case 'move':
        ids = topLevel(doc, sel);
        break;
      case 'pivot':
        ids = sel;
        break;
      case 'resize':
        ids = selectedCubes(doc, sel);
        break;
      case 'rotate':
        ids = rotationTargets(doc, sel).ids;
        break;
    }
    return ids.length > 0 ? { kind: editor.editTool, ids } : null;
  }

  /** Places the gizmo on the drawn state of its targets (previews included). */
  private placeGizmo(): void {
    const t = this.drag ? { kind: this.drag.kind, ids: this.drag.ids } : this.gizmoTargets();
    const doc = this.view.current;
    const first = t?.ids[0];
    const pivot = first ? this.view.pivot(first) : undefined;
    // No handles on parts that are not drawn (hidden or isolated away).
    if (!t || !doc || !first || !pivot || !t.ids.some((id) => this.view.shown(id))) {
      this.gizmo.hide();
      return;
    }
    const pos = new THREE.Vector3();
    const quat = new THREE.Quaternion();
    const extra: Placement = {};
    let axes: [boolean, boolean, boolean] = [true, true, true];
    switch (t.kind) {
      case 'move': {
        const box = this.view.bounds(cubesOf(doc, t.ids));
        if (box) box.getCenter(pos);
        else pivot.getWorldPosition(pos);
        this.view.parentObject(first).getWorldQuaternion(quat);
        break;
      }
      case 'pivot':
        pivot.getWorldPosition(pos);
        this.view.parentObject(first).getWorldQuaternion(quat);
        break;
      case 'rotate': {
        const n = doc.cubes[first] ?? doc.groups[first];
        pivot.getWorldPosition(pos);
        this.view.parentObject(first).getWorldQuaternion(quat);
        axes = allowedAxes(doc, t.ids);
        extra.ringAxes = gimbalAxes(n.rotation);
        break;
      }
      case 'resize': {
        const c = doc.cubes[first];
        const lo: Vec3 = [0, 1, 2].map((k) => c.from[k] - c.inflate - c.origin[k]) as Vec3;
        const hi: Vec3 = [0, 1, 2].map((k) => c.from[k] + c.size[k] + c.inflate - c.origin[k]) as Vec3;
        const mid: Vec3 = [(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2];
        pivot.updateWorldMatrix(true, false);
        pos.set(mid[0], mid[1], mid[2]).applyMatrix4(pivot.matrixWorld);
        pivot.getWorldQuaternion(quat);
        extra.box = { min: [lo[0] - mid[0], lo[1] - mid[1], lo[2] - mid[2]], max: [hi[0] - mid[0], hi[1] - mid[1], hi[2] - mid[2]] };
        break;
      }
    }
    this.gizmo.setLayout(t.kind, axes);
    const unit = worldPerPixel(this.rig.halfHeightAt(pos), this.height) * GIZMO_PX;
    this.gizmo.place(pos, quat, unit, extra);
  }

  private startDrag(handle: Handle, e: PointerEvent): void {
    const doc = editor.doc;
    const t = this.gizmoTargets();
    if (!doc || !t || t.kind !== handle.kind) return;
    const frame = this.gizmo.root.quaternion.clone();
    const origin = this.gizmo.root.position.clone();
    const { o, d } = this.rayVecs();
    let axis = new THREE.Vector3().setComponent(handle.axis, 1).applyQuaternion(frame);
    let ref = new THREE.Vector3();
    let start: number | null;
    if (handle.kind === 'rotate') {
      const n = doc.cubes[t.ids[0]] ?? doc.groups[t.ids[0]];
      const a = gimbalAxes(n.rotation)[handle.axis];
      axis = new THREE.Vector3(a[0], a[1], a[2]).applyQuaternion(frame).normalize();
      const p = perpendicular([axis.x, axis.y, axis.z]);
      ref = new THREE.Vector3(p[0], p[1], p[2]);
      start = ringAngle([origin.x, origin.y, origin.z], [axis.x, axis.y, axis.z], p, o, d);
    } else {
      start = axisParam([origin.x, origin.y, origin.z], [axis.x, axis.y, axis.z], o, d);
    }
    if (start === null) return;
    const drag: Drag = {
      kind: handle.kind,
      handle,
      ids: t.ids,
      doc,
      preview: doc,
      origin,
      axis,
      ref,
      start,
      last: start,
      turned: 0,
      ops: [],
      lock: editor.acquireLock(),
      pointerId: e.pointerId,
    };
    this.drag = drag;
    void drag.lock.then((ok) => {
      if (!ok && this.drag === drag) this.cancelDrag(true);
    });
    this.rig.controls.enabled = false;
    this.capture(e.pointerId);
    this.gizmo.setActive(handle);
    this.setHover('');
    window.addEventListener('keydown', this.onDragKey, true);
    e.preventDefault();
  }

  private readonly onDragKey = (e: KeyboardEvent): void => {
    if (e.key !== 'Escape' || !this.drag) return;
    e.preventDefault();
    e.stopPropagation();
    this.cancelDrag(false);
  };

  private moveDrag(e: PointerEvent): void {
    const drag = this.drag!;
    this.aim(e.clientX, e.clientY);
    const { o, d } = this.rayVecs();
    const origin: Vec3 = [drag.origin.x, drag.origin.y, drag.origin.z];
    const axis: Vec3 = [drag.axis.x, drag.axis.y, drag.axis.z];
    const k = drag.handle.axis;
    const fine = e.shiftKey;
    let ops: SetOp[];
    if (drag.kind === 'rotate') {
      const a = ringAngle(origin, axis, [drag.ref.x, drag.ref.y, drag.ref.z], o, d);
      if (a === null) return;
      drag.turned += angleStep(drag.last, a);
      drag.last = a;
      ops = rotateOps(drag.doc, drag.ids, k, drag.turned / DEG, fine);
    } else {
      const t = axisParam(origin, axis, o, d);
      if (t === null) return;
      const amount = snap((t - drag.start) * (drag.kind === 'resize' ? drag.handle.side : 1), moveStep(fine));
      if (drag.kind === 'resize') {
        ops = resizeOps(drag.doc, drag.ids, k, drag.handle.side, amount);
      } else {
        const delta: Vec3 = [0, 0, 0];
        delta[k] = amount;
        ops =
          drag.kind === 'move'
            ? moveOps(drag.doc, drag.ids, clampMoveDelta(drag.doc, cubesOf(drag.doc, drag.ids), delta))
            : pivotOps(drag.doc, drag.ids, delta);
      }
    }
    if (JSON.stringify(ops) !== JSON.stringify(drag.ops)) {
      drag.ops = ops;
      drag.preview = previewDoc(drag.doc, ops);
      this.view.sync(drag.preview, this.viewState());
    }
    editor.touch();
    this.requestRender();
  }

  /** Ends the drag and sends its operations as one edit. */
  private async endDrag(): Promise<void> {
    const drag = this.drag;
    if (!drag) return;
    this.finishDrag(drag);
    if (drag.ops.length === 0) {
      this.refresh();
      return;
    }
    // Keep showing the result until the server's update arrives.
    this.held = { base: drag.doc, doc: drag.preview };
    this.refresh();
    const ok = await drag.lock;
    if (ok) await editor.sendEdit(drag.ops, editLabel(drag.kind, opTargets(drag.ops)));
    else editor.notify(tr('lockFailed'), 'error');
    if (this.held?.doc === drag.preview) this.held = null;
    this.refresh();
  }

  /** Drops the drag and its preview (Escape, lock refused). */
  private cancelDrag(lockFailed: boolean): void {
    const drag = this.drag;
    if (!drag) return;
    this.finishDrag(drag);
    this.refresh();
    if (lockFailed) editor.notify(tr('lockFailed'), 'error');
  }

  private finishDrag(drag: Drag): void {
    this.drag = null;
    window.removeEventListener('keydown', this.onDragKey, true);
    this.release(drag.pointerId);
    this.rig.controls.enabled = true;
    this.gizmo.setActive(null);
  }

  // ---- teardown ----------------------------------------------------------------

  dispose(): void {
    if (this.disposed) return;
    if (this.painting) this.stopPainting(true);
    if (this.drag) this.finishDrag(this.drag);
    this.disposed = true;
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = 0;
    for (const fn of this.cleanup.splice(0)) fn();
    this.rig.dispose();
    this.view.dispose();
    this.gizmo.dispose();
    this.stage.dispose();
    this.materials.dispose();
    this.renderer.dispose();
  }
}
