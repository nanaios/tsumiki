// The viewer's 3D view: the editor's own scene parts (viewport/stage.ts,
// materials.ts, modelview.ts, camera.ts) without the editing. It shows a
// model document with its textures, starts at the angle of Claude's render
// and frames the whole model; while nobody has turned the camera it frames
// the model again after every change (the model grows while Claude works).

import * as THREE from 'three';
import { TextureBuffer } from '../lib/textures';
import type { Doc, Vec3 } from '../lib/types';
import { CameraRig } from '../viewport/camera';
import { fitHalf, modelSphere, renderDirection } from '../viewport/follow';
import { COLORS, Materials } from '../viewport/materials';
import { ModelView, type ViewState } from '../viewport/modelview';
import { Stage } from '../viewport/stage';

/** The editor's starting direction (the render tool's iso: yaw 45, pitch 30). */
const ISO = renderDirection(45, 30);

/** Where an empty model is framed, by kind (the editor's grid centers). */
function emptySphere(kind: string): { center: Vec3; radius: number } {
  return kind === 'entity' ? { center: [0, 8, 0], radius: 16 } : { center: [8, 8, 8], radius: 14 };
}

export class ViewerScene {
  private readonly renderer: THREE.WebGLRenderer;
  private readonly scene = new THREE.Scene();
  private readonly stage = new Stage();
  private readonly materials = new Materials();
  private readonly view: ModelView;
  private readonly rig: CameraRig;
  private readonly ro: ResizeObserver;
  private doc: Doc | null = null;
  private textures = new Map<string, TextureBuffer>();
  private dir: Vec3 = ISO;
  private frame = 0;
  private width = 0;
  private height = 0;
  /** The human turned, moved or zoomed the camera: changes no longer reframe. */
  moved = false;

  /** Throws when WebGL is not available. */
  constructor(
    private readonly host: HTMLElement,
    canvas: HTMLCanvasElement,
  ) {
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true });
    this.scene.background = new THREE.Color(COLORS.background);
    this.view = new ModelView(this.materials);
    this.scene.add(this.stage.root, this.view.root);
    this.rig = new CameraRig(canvas);
    this.rig.controls.addEventListener('change', () => this.requestRender());
    this.rig.controls.addEventListener('start', () => {
      this.moved = true;
    });
    this.ro = new ResizeObserver(() => this.resize());
    this.ro.observe(host);
    this.resize();
  }

  /** The direction of Claude's render (yaw and pitch in degrees; missing = iso). */
  setAngle(yaw: number | undefined, pitch: number | undefined): void {
    this.dir = yaw !== undefined && pitch !== undefined ? renderDirection(yaw, pitch) : ISO;
  }

  /** Shows a document with its textures (base64 PNGs by texture ID). */
  async setModel(doc: Doc, textures: Record<string, string>): Promise<void> {
    const buffers = new Map<string, TextureBuffer>();
    for (const t of doc.textures) {
      const b64 = textures[t.id];
      if (!b64) continue;
      try {
        buffers.set(t.id, await TextureBuffer.fromBase64PNG(t.id, b64));
      } catch {
        // A texture that cannot be read shows as untextured faces.
      }
    }
    const first = this.doc === null;
    this.doc = doc;
    this.textures = buffers;
    this.stage.setKind(doc.kind);
    this.materials.sync(doc, this.textures);
    this.view.sync(doc, this.viewState(doc));
    this.view.refreshMaterials();
    if (first || !this.moved) this.fit();
    this.requestRender();
  }

  /** Back to the render's angle, framing the whole model; changes reframe again. */
  reset(): void {
    this.moved = false;
    this.fit();
  }

  /** Wheel zooms only when allowed (inline, the wheel scrolls the chat unless Ctrl or ⌘ is held). */
  setWheelZoom(on: boolean): void {
    this.rig.controls.enableZoom = on;
  }

  dispose(): void {
    cancelAnimationFrame(this.frame);
    this.ro.disconnect();
    this.view.sync(null, this.viewState(null));
    this.materials.dispose();
    this.stage.dispose();
    this.rig.dispose();
    this.renderer.dispose();
    this.renderer.forceContextLoss();
  }

  private viewState(doc: Doc | null): ViewState {
    // Like the render tool: textured when the model has textures, else flat colors per part.
    const display = doc && doc.textures.length > 0 ? 'textured' : 'solid';
    return { display, mode: 'edit', selection: [], isolated: null, pixelGrid: false, hover: '' };
  }

  private fit(): void {
    if (!this.doc) return;
    const s = modelSphere(this.doc, null) ?? emptySphere(this.doc.kind);
    const radius = Math.max(s.radius, 1);
    this.rig.setView({ target: s.center, dir: this.dir, half: fitHalf(radius, this.rig.lens()) });
    this.requestRender();
  }

  private resize(): void {
    const w = Math.max(1, Math.floor(this.host.clientWidth));
    const h = Math.max(1, Math.floor(this.host.clientHeight));
    if (w === this.width && h === this.height) return;
    this.width = w;
    this.height = h;
    this.renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
    this.renderer.setSize(w, h, false);
    this.rig.setSize(w, h);
    if (!this.moved) this.fit();
    this.requestRender();
  }

  private requestRender(): void {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.renderer.render(this.scene, this.rig.camera);
    });
  }
}
