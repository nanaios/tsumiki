// The viewport's cameras: a perspective and an orthographic camera that
// share one OrbitControls (left drag orbits, right drag pans, the wheel
// zooms toward the cursor; Shift+left drag zooms, see setLeftButton), the
// camera presets, the framing of a box, the views of follow.ts, and the
// fixed cameras of the display tab (setFov, setOrthographic, setLocked).

import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import type { Vec3 } from '../lib/types';
import type { CamView, Lens } from './follow';
import { distanceForHalfHeight, fitDistance, fitOrthoHalfHeight, halfHeightAt } from './math';

/** Vertical field of view of the perspective camera (degrees). */
export const FOV = 40;
const FAR = 20000;

export class CameraRig {
  readonly persp = new THREE.PerspectiveCamera(FOV, 1, 0.25, FAR);
  readonly ortho = new THREE.OrthographicCamera(-1, 1, 1, -1, -FAR, FAR);
  readonly controls: OrbitControls;
  private aspect = 1;
  /** Half of the orthographic frustum height at zoom 1. */
  private orthoHalf = 32;
  /** The perspective camera's vertical field of view (FOV, or the game's for the display tab's first person). */
  private fov = FOV;
  /** Whether the camera ignores the mouse (setLocked). */
  locked = false;

  constructor(dom: HTMLElement) {
    this.persp.position.set(40, 40, -40);
    this.controls = new OrbitControls(this.persp, dom);
    const c = this.controls;
    c.enableDamping = false;
    c.zoomToCursor = true;
    c.screenSpacePanning = true;
    c.minDistance = 0.5;
    c.maxDistance = 8000;
    c.minZoom = 0.02;
    c.maxZoom = 400;
    c.rotateSpeed = 0.8;
    c.mouseButtons = { LEFT: THREE.MOUSE.ROTATE, MIDDLE: THREE.MOUSE.DOLLY, RIGHT: THREE.MOUSE.PAN };
    this.updateOrtho();
  }

  /** The camera in use. */
  get camera(): THREE.PerspectiveCamera | THREE.OrthographicCamera {
    return this.orthographic ? this.ortho : this.persp;
  }

  get orthographic(): boolean {
    return this.controls.object === this.ortho;
  }

  /** Left drag zooms (Shift held at the start) or orbits. */
  setLeftButton(zoom: boolean): void {
    this.controls.mouseButtons.LEFT = zoom ? THREE.MOUSE.DOLLY : THREE.MOUSE.ROTATE;
  }

  setSize(width: number, height: number): void {
    this.aspect = Math.max(width, 1) / Math.max(height, 1);
    this.persp.aspect = this.aspect;
    this.persp.updateProjectionMatrix();
    this.updateOrtho();
  }

  private updateOrtho(): void {
    const h = this.orthoHalf;
    this.ortho.left = -h * this.aspect;
    this.ortho.right = h * this.aspect;
    this.ortho.top = h;
    this.ortho.bottom = -h;
    this.ortho.updateProjectionMatrix();
  }

  /** The distance from the camera to the orbit target. */
  distance(): number {
    return this.camera.position.distanceTo(this.controls.target);
  }

  /** Unit vector from the target to the camera. */
  direction(): Vec3 {
    const d = this.camera.position.clone().sub(this.controls.target);
    if (d.lengthSq() < 1e-12) return [0, 0, -1];
    d.normalize();
    return [d.x, d.y, d.z];
  }

  /**
   * Half of the visible height at a world point (for screen-constant sizes):
   * perspective at the point's depth, orthographic from the frustum and zoom.
   */
  halfHeightAt(point: THREE.Vector3): number {
    if (this.orthographic) return this.orthoHalf / this.ortho.zoom;
    const cam = this.persp;
    const forward = new THREE.Vector3();
    cam.getWorldDirection(forward);
    const depth = Math.max(point.clone().sub(cam.position).dot(forward), 0.01);
    return halfHeightAt(depth, cam.fov);
  }

  /** Looks at target from direction dir (target to camera) at distance. */
  look(dir: Vec3, target: THREE.Vector3, distance: number): void {
    const d = new THREE.Vector3(dir[0], dir[1], dir[2]).normalize();
    this.controls.target.copy(target);
    for (const cam of [this.persp, this.ortho]) {
      cam.position.copy(target).addScaledVector(d, distance);
      cam.up.set(0, 1, 0);
      cam.lookAt(target);
    }
    this.controls.update();
  }

  /** Turns the camera to a direction around the current target, keeping the distance. */
  turn(dir: Vec3): void {
    this.look(dir, this.controls.target.clone(), this.distance());
  }

  /** Frames a box (its bounding sphere) from direction dir. */
  frame(box: THREE.Box3, dir: Vec3 = this.direction()): void {
    const sphere = box.getBoundingSphere(new THREE.Sphere());
    const r = Math.max(sphere.radius, 1);
    const dist = fitDistance(r, this.fov, this.aspect);
    this.orthoHalf = fitOrthoHalfHeight(r, this.aspect);
    this.ortho.zoom = 1;
    this.updateOrtho();
    this.look(dir, sphere.center, dist);
  }

  /** The current view (follow.ts): target, direction and the visible half height at the target. */
  view(): CamView {
    const t = this.controls.target;
    return { target: [t.x, t.y, t.z], dir: this.direction(), half: this.halfHeightAt(t) };
  }

  /** The projection, for follow.ts. */
  lens(): Lens {
    return { ortho: this.orthographic, fov: this.fov, aspect: this.aspect };
  }

  /** Shows a view (see view()): the perspective camera by its distance, the orthographic one by its zoom. */
  setView(v: CamView): void {
    const half = Math.max(v.half, 1e-3);
    this.look(v.dir, new THREE.Vector3(v.target[0], v.target[1], v.target[2]), distanceForHalfHeight(half, this.fov));
    if (this.orthographic) {
      this.ortho.zoom = this.orthoHalf / half;
      this.ortho.updateProjectionMatrix();
    }
  }

  /** Sets the perspective camera's vertical field of view in degrees (FOV is the editor's own). */
  setFov(fov: number): void {
    if (fov === this.fov) return;
    this.fov = fov;
    this.persp.fov = fov;
    this.persp.updateProjectionMatrix();
  }

  /** Uses the orthographic (true) or the perspective camera; setView places it afterwards. */
  setOrthographic(on: boolean): void {
    if (on !== this.orthographic) this.toggleProjection();
  }

  /** A locked camera ignores the mouse (the display tab's inventory and first person views are fixed, as in the game). */
  setLocked(locked: boolean): void {
    this.locked = locked;
    this.controls.enabled = !locked;
  }

  /** Switches between perspective and orthographic, keeping the view's size at the target. */
  toggleProjection(): void {
    const target = this.controls.target.clone();
    const dir = this.direction();
    if (this.orthographic) {
      const h = this.orthoHalf / this.ortho.zoom;
      this.controls.object = this.persp;
      this.look(dir, target, distanceForHalfHeight(h, this.fov));
    } else {
      // Only the active camera follows the controls: measure before switching.
      const dist = this.distance();
      this.orthoHalf = halfHeightAt(dist, this.fov);
      this.ortho.zoom = 1;
      this.updateOrtho();
      this.controls.object = this.ortho;
      this.look(dir, target, dist);
    }
  }

  dispose(): void {
    this.controls.dispose();
  }
}
