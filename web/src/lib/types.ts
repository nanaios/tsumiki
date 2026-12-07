// Types shared by the whole editor. The model document mirrors the Go type
// model.Doc (internal/model/doc.go); the messages mirror the WebSocket
// protocol implemented in internal/server.

export type Vec3 = [number, number, number];
export type Kind = 'entity' | 'block' | 'item';
export type UVMode = 'box' | 'per_face';
export type Dir = 'north' | 'east' | 'south' | 'west' | 'up' | 'down';
export const DIRS: Dir[] = ['north', 'east', 'south', 'west', 'up', 'down'];

export interface Face {
  /** [x1, y1, x2, y2] in UV space (Doc.texture_size units). x1 > x2 or y1 > y2 = mirrored. */
  uv: [number, number, number, number];
  /** Texture ID ("t1") or "" for none. Entity models always use textures[0]. */
  texture: string;
  /** UV rotation, clockwise: 0, 90, 180 or 270. */
  rotation: number;
  cullface: string;
  /** -1 = no tint. */
  tintindex: number;
  /** false = the face does not exist. */
  enabled: boolean;
}

export interface Cube {
  id: string;
  name: string;
  /** Parent group ID, "" for the root. */
  parent: string;
  from: Vec3;
  size: Vec3;
  /** Rotation pivot. */
  origin: Vec3;
  /** Degrees; a point is turned around X first, then Y, then Z (R = Rz*Ry*Rx). */
  rotation: Vec3;
  inflate: number;
  /** Box UV mirror. */
  mirror: boolean;
  uv_offset: [number, number];
  visible: boolean;
  /** Always all six. In Box UV models the UVs follow from uv_offset/size/mirror. */
  faces: Record<Dir, Face>;
}

export interface Group {
  id: string;
  name: string;
  parent: string;
  origin: Vec3;
  rotation: Vec3;
  visible: boolean;
  /** Ordered child IDs (groups "g..." and cubes "c..."). */
  children: string[];
}

export interface PaletteColor {
  name: string;
  /** "#rrggbb" or "#rrggbbaa". */
  color: string;
}

export interface TextureMeta {
  id: string;
  name: string;
  /** Workspace-relative PNG path. */
  path: string;
  width: number;
  height: number;
  palette: PaletteColor[];
}

/** The display contexts of block and item models (the keys of Minecraft's "display"), in the editor's order. */
export type DisplaySlot =
  | 'thirdperson_righthand'
  | 'thirdperson_lefthand'
  | 'firstperson_righthand'
  | 'firstperson_lefthand'
  | 'head'
  | 'gui'
  | 'ground'
  | 'fixed'
  | 'on_shelf';
export const DISPLAY_SLOTS: DisplaySlot[] = [
  'thirdperson_righthand',
  'thirdperson_lefthand',
  'firstperson_righthand',
  'firstperson_lefthand',
  'head',
  'gui',
  'ground',
  'fixed',
  'on_shelf',
];

/** How the game shows the model in one display slot (lib/display.ts). */
export interface DisplayTransform {
  /** Degrees; around X, then Y, then Z of the turned frame (R = Rx·Ry·Rz). */
  rotation: Vec3;
  /** Pixels. */
  translation: Vec3;
  scale: Vec3;
}

/** The model structure (no pixels). Mirrors Go model.Doc. */
export interface Doc {
  id: string;
  name: string;
  kind: Kind;
  uv_mode: UVMode;
  /** UV space [width, height]. */
  texture_size: [number, number];
  /** Top-level child IDs in order. */
  root: string[];
  groups: Record<string, Group>;
  cubes: Record<string, Cube>;
  textures: TextureMeta[];
  /** Block and item models: the display slots the model sets (missing = none). */
  display?: Partial<Record<DisplaySlot, DisplayTransform>>;
  /** Block and item models: the parent model (missing = unset; the export writes minecraft:block/block). */
  parent_model?: string;
  /** Block and item models: "front" = lit from the front in the GUI (missing = the side light). */
  gui_light?: 'front';
}

export type LockHolder = 'free' | 'claude' | 'human';

export interface LockState {
  holder: LockHolder;
  /** What the holder is doing (Claude's edit label). */
  label: string;
  /** Seconds until the lock is released if the holder stays idle (0 when free). */
  expires_in: number;
  /** Claude asked for the lock while the human holds it. */
  requested: boolean;
  request_note: string;
}

export interface HistoryState {
  can_undo: boolean;
  can_redo: boolean;
  undo_label: string;
  redo_label: string;
}

export interface ModelInfo {
  id: string;
  name: string;
  kind: Kind;
  loaded: boolean;
  viewers: number;
  lock: LockHolder;
  saved: boolean;
}

export interface ErrorInfo {
  code: string;
  message: string;
}

export interface EditorConfig {
  claude_lock_seconds: number;
  human_lock_seconds: number;
  modid: string;
}

// ---- Client -> server messages -------------------------------------------

export type ClientMessage =
  | { t: 'hello'; model: string; client: string }
  | { t: 'list' }
  | { t: 'op'; id: number; kind: 'edit'; ops: unknown[]; label: string }
  | { t: 'op'; id: number; kind: 'texture'; texture: string; ops: unknown[]; label: string }
  | { t: 'undo'; id: number }
  | { t: 'redo'; id: number }
  | { t: 'lock'; id: number; action: 'acquire' | 'release' | 'take' }
  | { t: 'select'; ids: string[] }
  | { t: 'save'; id: number }
  | { t: 'export'; id: number }
  | { t: 'touch' }
  | { t: 'resync' }
  | { t: 'create'; id: number; kind: Kind; name: string; texture_size?: [number, number] };

// ---- Server -> client messages -------------------------------------------

export interface SnapshotMessage {
  t: 'snapshot';
  rev: number;
  doc: Doc;
  /** Texture ID -> base64 PNG. */
  textures: Record<string, string>;
  lock: LockState;
  history: HistoryState;
  saved: boolean;
  /** The human selection last sent by any editor tab. */
  selection: string[];
  /** This tab's client ID as the server knows it. */
  you: string;
  config: EditorConfig;
}

export interface UpdateMessage {
  t: 'update';
  rev: number;
  actor: 'claude' | 'human';
  /** Client ID of the editor tab that made the change ("" for Claude). */
  by: string;
  label: string;
  /** Part IDs added or changed (for highlighting Claude's changes). */
  touched: string[];
  doc: Doc;
  history: HistoryState;
  saved: boolean;
}

/** New pixels for a rectangle of a texture; sent right after its update. */
export interface TexMessage {
  t: 'tex';
  rev: number;
  texture: string;
  x: number;
  y: number;
  w: number;
  h: number;
  /** base64 of w*h*4 bytes, non-premultiplied RGBA, row-major. */
  rgba: string;
}

/** A whole texture (created, resized, or restored by undo). */
export interface TexFullMessage {
  t: 'tex_full';
  rev: number;
  texture: string;
  /** base64 PNG. */
  png: string;
}

export interface LockMessage {
  t: 'lock';
  lock: LockState;
}

export interface SavedMessage {
  t: 'saved';
  saved: boolean;
  rev: number;
}

export interface SelectionMessage {
  t: 'selection';
  ids: string[];
}

/** Claude rendered the model (the render tool; nothing changed). "Follow Claude" turns the 3D view the same way. */
export interface RenderMessage {
  t: 'render';
  /** The view name ("iso", "front", ..., "sheet"), "" for explicit angles. */
  view: string;
  /** Camera angles in degrees, as the render tool counts them (yaw 0 = front, 90 = right side; pitch 90 = from above); the sheet gives its first view's (iso). */
  yaw: number;
  pitch: number;
}

export interface AckMessage {
  t: 'ack';
  id: number;
  ok: boolean;
  rev?: number;
  error?: ErrorInfo;
  /** Extra data: { aliases } for ops, { model } for create, { written, skipped } for export. */
  result?: { aliases?: Record<string, string>; model?: string; written?: string[]; skipped?: string[] };
}

export interface ModelsMessage {
  t: 'models';
  models: ModelInfo[];
}

export interface ErrorMessage {
  t: 'error';
  code: string;
  message: string;
}

export interface ClosedMessage {
  t: 'closed';
}

export type ServerMessage =
  | SnapshotMessage
  | UpdateMessage
  | TexMessage
  | TexFullMessage
  | LockMessage
  | SavedMessage
  | SelectionMessage
  | RenderMessage
  | AckMessage
  | ModelsMessage
  | ErrorMessage
  | ClosedMessage;

// ---- Editor UI state ------------------------------------------------------

/** The editor's tabs: shape, texture, and display settings (block and item models only). */
export type Mode = 'edit' | 'paint' | 'display';
export type EditTool = 'move' | 'resize' | 'rotate' | 'pivot';
export type PaintTool = 'pen' | 'eraser' | 'fill' | 'gradient' | 'picker' | 'line' | 'rect';
export type DisplayMode = 'textured' | 'solid' | 'wireframe';

/** Camera presets (Blockbench numpad keys 1/2/4/6/7/8/9). */
export type CameraPreset = 'initial' | 'bottom' | 'south' | 'north' | 'east' | 'top' | 'west';

export type ViewCommand =
  | { type: 'preset'; preset: CameraPreset }
  | { type: 'toggle_projection' }
  | { type: 'focus_selection' }
  /** Show what Claude did last: its latest change or render ("Follow Claude" was switched on or resumed). */
  | { type: 'follow' };

/** Texture pixels Claude changed (one `tex` message). */
export interface PaintedRect {
  texture: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

/**
 * What Claude did, passed from the editor to the 3D view, which moves the
 * camera to it ("Follow Claude", viewport/follow.ts). A change comes as an
 * update first; the pixels it painted follow as `paint` with the same
 * revision. `render`: Claude looked at the model from these angles (the
 * render tool; degrees, see RenderMessage).
 */
export type ClaudeChange =
  | { kind: 'update'; rev: number; touched: string[]; before: Doc | null; after: Doc }
  | { kind: 'paint'; rev: number; rect: PaintedRect }
  | { kind: 'render'; view: string; yaw: number; pitch: number };
