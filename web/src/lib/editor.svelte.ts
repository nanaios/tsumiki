// The editor's state: the model (as last sent by the server), the lock, the
// undo state, the textures, and the local UI state (selection, mode, tools,
// colors). Components read `editor.*` (reactive) and call its methods.
//
// Every change to the model goes to the server as operations (see
// sendEdit / sendTexture). The server applies them, then broadcasts an
// `update` (new document) and `tex` patches, which replace the local state.
// Local previews (dragging, painting) are only visual until then.

import { Connection, newClientId, type ConnectionStatus } from './connection';
import { TextureBuffer } from './textures';
import { base64ToBytes } from './png';
import { t } from './i18n';
import type {
  AckMessage,
  CameraPreset,
  ClaudeChange,
  Cube,
  DisplayMode,
  DisplaySlot,
  Doc,
  EditorConfig,
  EditTool,
  Group,
  HistoryState,
  LockState,
  Mode,
  PaintTool,
  ServerMessage,
  ViewCommand,
} from './types';

export interface Toast {
  id: number;
  kind: 'info' | 'error' | 'request';
  text: string;
  /** For 'request' toasts (Claude asks for the lock). */
  action?: { label: string; run: () => void };
}

const FREE_LOCK: LockState = { holder: 'free', label: '', expires_in: 0, requested: false, request_note: '' };
const EMPTY_HISTORY: HistoryState = { can_undo: false, can_redo: false, undo_label: '', redo_label: '' };

/** How long Claude's changes stay highlighted (ms). */
export const HIGHLIGHT_MS = 4000;

/** localStorage key of the "Follow Claude" switch ("0" = off; on by default). */
const FOLLOW_KEY = 'tsumiki.followClaude';

function loadFollow(): boolean {
  try {
    return (typeof localStorage !== 'undefined' ? localStorage.getItem(FOLLOW_KEY) : null) !== '0';
  } catch {
    return true; // storage disabled
  }
}

function saveFollow(on: boolean): void {
  try {
    localStorage.setItem(FOLLOW_KEY, on ? '1' : '0');
  } catch {
    // not remembered
  }
}

export class EditorState {
  // ---- connection and model ----
  modelId = $state('');
  status = $state<ConnectionStatus>('connecting');
  /** The model does not exist (or the ID is invalid). */
  notFound = $state(false);
  /** The document from the server (replaced wholesale on every update). */
  doc = $state.raw<Doc | null>(null);
  rev = $state(0);
  lock = $state.raw<LockState>(FREE_LOCK);
  /** Seconds left on the lock, counting down locally between lock messages. */
  lockRemaining = $state(0);
  history = $state.raw<HistoryState>(EMPTY_HISTORY);
  saved = $state(true);
  config = $state.raw<EditorConfig>({ claude_lock_seconds: 60, human_lock_seconds: 60, modid: '' });
  readonly clientId = newClientId();

  // ---- textures ----
  /** Texture pixels by texture ID (not reactive; watch texVersion). */
  readonly textures = new Map<string, TextureBuffer>();
  /** Incremented whenever any texture's pixels or size change. */
  texVersion = $state(0);

  // ---- UI state ----
  selection = $state.raw<string[]>([]);
  /** The human selection last reported by any tab (what Claude sees). */
  sharedSelection = $state.raw<string[]>([]);
  mode = $state<Mode>('edit');
  /** The display slot the display tab shows and edits. */
  displaySlot = $state<DisplaySlot>('thirdperson_righthand');
  editTool = $state<EditTool>('move');
  paintTool = $state<PaintTool>('pen');
  /** Primary paint color, "#rrggbb" or "#rrggbbaa". */
  color = $state('#000000');
  /** Secondary color (right mouse button). */
  color2 = $state('#ffffff');
  brushSize = $state(1);
  /** Texture used by the UV panel and painting ("" = the first one). */
  activeTexture = $state('');
  display = $state<DisplayMode>('textured');
  showGrid = $state(true);
  sidebars = $state(true);
  /** Part ID -> time (performance.now) until which it is highlighted. */
  highlights = $state.raw<Record<string, number>>({});
  toasts = $state<Toast[]>([]);
  /** The force-unlock confirmation dialog is open. */
  forceDialog = $state(false);
  /** View-only isolation ("hide everything except selection", key I): the IDs kept visible, or null. */
  isolated = $state.raw<string[] | null>(null);
  /** "Follow Claude": the 3D view's camera moves to Claude's changes and turns to the angles of its renders (viewport/follow.ts). Kept in localStorage. */
  follow = $state(loadFollow());
  /** Following is paused because the human moved the camera while Claude held the lock (until that lock ends or resumeFollow). */
  followPaused = $state(false);

  private conn: Connection | null = null;
  private lockAt = 0;
  private lastTouch = 0;
  private toastId = 1;
  private viewListeners = new Set<(c: ViewCommand) => void>();
  private claudeListeners = new Set<(c: ClaudeChange) => void>();
  /** Revision of the last update Claude made (its texture patches come with the same revision), 0 after other updates. */
  private claudeRev = 0;
  private lastRequested = false;
  private ticker: ReturnType<typeof setInterval> | null = null;

  // ---- derived ----

  /** Tools that change the model are enabled (Claude does not hold the lock). */
  get canEdit(): boolean {
    return this.status === 'open' && this.doc !== null && this.lock.holder !== 'claude';
  }

  /** The texture painting and the UV panel work on. */
  get currentTexture(): string {
    const d = this.doc;
    if (!d || d.textures.length === 0) return '';
    if (this.activeTexture && d.textures.some((x) => x.id === this.activeTexture)) return this.activeTexture;
    return d.textures[0].id;
  }

  get selectedCubes(): Cube[] {
    const d = this.doc;
    if (!d) return [];
    return this.selection.map((id) => d.cubes[id]).filter((c): c is Cube => !!c);
  }

  get selectedGroups(): Group[] {
    const d = this.doc;
    if (!d) return [];
    return this.selection.map((id) => d.groups[id]).filter((g): g is Group => !!g);
  }

  isHighlighted(id: string): boolean {
    const until = this.highlights[id];
    return until !== undefined && until > performance.now();
  }

  // ---- connection ----

  /** Opens the editor for a model ID. */
  connect(modelId: string): void {
    this.modelId = modelId;
    this.conn?.close();
    this.conn = new Connection(
      (m) => this.handle(m),
      (s) => (this.status = s),
      () => this.conn!.send({ t: 'hello', model: modelId, client: this.clientId }),
    );
    this.conn.connect();
    if (!this.ticker) this.ticker = setInterval(() => this.tick(), 250);
  }

  disconnect(): void {
    this.conn?.close();
    this.conn = null;
    if (this.ticker) clearInterval(this.ticker);
    this.ticker = null;
  }

  private tick(): void {
    if (this.lock.holder !== 'free') {
      const left = Math.max(0, this.lock.expires_in - (performance.now() - this.lockAt) / 1000);
      this.lockRemaining = Math.round(left);
    } else {
      this.lockRemaining = 0;
    }
    const now = performance.now();
    const h = this.highlights;
    let expired = false;
    for (const id in h) if (h[id] <= now) expired = true;
    if (expired) {
      const n: Record<string, number> = {};
      for (const id in h) if (h[id] > now) n[id] = h[id];
      this.highlights = n;
    }
  }

  private handle(m: ServerMessage): void {
    switch (m.t) {
      case 'snapshot':
        void this.applySnapshot(m);
        break;
      case 'update': {
        const before = this.doc;
        this.rev = m.rev;
        this.doc = m.doc;
        this.history = m.history;
        this.saved = m.saved;
        this.syncTextureMeta();
        this.pruneSelection();
        this.claudeRev = m.actor === 'claude' ? m.rev : 0;
        if (m.actor === 'claude' && m.touched.length > 0) {
          const until = performance.now() + HIGHLIGHT_MS;
          const n = { ...this.highlights };
          for (const id of m.touched) n[id] = until;
          this.highlights = n;
        }
        if (m.actor === 'claude') this.emitClaude({ kind: 'update', rev: m.rev, touched: m.touched, before, after: m.doc });
        break;
      }
      case 'tex': {
        const buf = this.textures.get(m.texture);
        if (buf) {
          buf.applyPatch(m.x, m.y, m.w, m.h, base64ToBytes(m.rgba));
          this.texVersion++;
        }
        if (this.claudeRev > 0 && m.rev === this.claudeRev) {
          this.emitClaude({ kind: 'paint', rev: m.rev, rect: { texture: m.texture, x: m.x, y: m.y, w: m.w, h: m.h } });
        }
        break;
      }
      case 'tex_full': {
        const existing = this.textures.get(m.texture);
        if (existing) {
          void existing.replaceFromBase64PNG(m.png).then(() => this.texVersion++);
        } else {
          void TextureBuffer.fromBase64PNG(m.texture, m.png).then((b) => {
            this.textures.set(m.texture, b);
            this.texVersion++;
          });
        }
        break;
      }
      case 'lock':
        this.setLock(m.lock);
        break;
      case 'saved':
        this.saved = m.saved;
        break;
      case 'selection':
        this.sharedSelection = m.ids;
        break;
      case 'render':
        this.emitClaude({ kind: 'render', view: m.view, yaw: m.yaw, pitch: m.pitch });
        break;
      case 'error':
        if (m.code === 'NOT_FOUND' || m.code === 'INVALID_OP') {
          this.notFound = true;
          this.disconnect();
        } else {
          this.notify(`${m.code}: ${m.message}`, 'error');
        }
        break;
      case 'closed':
        // The server unloaded the model or is stopping; reconnecting reloads it.
        break;
    }
  }

  private async applySnapshot(m: Extract<ServerMessage, { t: 'snapshot' }>): Promise<void> {
    const bufs = await Promise.all(
      Object.entries(m.textures).map(([id, png]) => TextureBuffer.fromBase64PNG(id, png).catch(() => null)),
    );
    this.textures.clear();
    for (const b of bufs) if (b) this.textures.set(b.id, b);
    this.texVersion++;
    this.rev = m.rev;
    this.doc = m.doc;
    this.history = m.history;
    this.saved = m.saved;
    this.config = m.config;
    this.sharedSelection = m.selection;
    this.setLock(m.lock);
    this.notFound = false;
    this.pruneSelection();
  }

  private setLock(l: LockState): void {
    // Claude's lock ended (released, expired or taken): follow again next time.
    if (this.lock.holder === 'claude' && l.holder !== 'claude') this.followPaused = false;
    this.lock = l;
    this.lockAt = performance.now();
    this.lockRemaining = Math.round(l.expires_in);
    if (l.requested && !this.lastRequested) {
      this.notify(l.request_note ? `${t('lock.requested')}: ${l.request_note}` : t('lock.requested'), 'request', {
        label: t('lock.giveToClaude'),
        run: () => void this.releaseLock(),
      });
    }
    this.lastRequested = l.requested;
  }

  /** Drops textures that no longer exist. */
  private syncTextureMeta(): void {
    const d = this.doc;
    if (!d) return;
    const ids = new Set(d.textures.map((x) => x.id));
    let changed = false;
    for (const id of [...this.textures.keys()]) {
      if (!ids.has(id)) {
        this.textures.delete(id);
        changed = true;
      }
    }
    if (changed) this.texVersion++;
  }

  private pruneSelection(): void {
    const d = this.doc;
    if (!d) return;
    const kept = this.selection.filter((id) => d.cubes[id] || d.groups[id]);
    if (kept.length !== this.selection.length) this.selection = kept;
  }

  // ---- actions (all go through the server) ----

  /** Sends edit operations (see help topic edit.ops). Shows an error toast on failure. */
  async sendEdit(ops: unknown[], label: string): Promise<AckMessage> {
    return this.report(await this.request({ t: 'op', kind: 'edit', ops, label }));
  }

  /** Sends texture operations for a texture (see help topic texture.ops). */
  async sendTexture(texture: string, ops: unknown[], label: string): Promise<AckMessage> {
    const ack = await this.request({ t: 'op', kind: 'texture', texture, ops, label });
    if (!ack.ok) this.resync(); // drop the local preview
    return this.report(ack);
  }

  async undo(): Promise<void> {
    this.report(await this.request({ t: 'undo' }), true);
  }

  async redo(): Promise<void> {
    this.report(await this.request({ t: 'redo' }), true);
  }

  /** Exports the JSON model files (block and item models). */
  async exportJSON(): Promise<AckMessage> {
    const ack = this.report(await this.request({ t: 'export' }));
    if (ack.ok) this.notify(t('status.exported', { n: ack.result?.written?.length ?? 0 }), 'info');
    return ack;
  }

  async save(): Promise<void> {
    const ack = this.report(await this.request({ t: 'save' }));
    if (ack.ok) this.notify(t('status.savedToast'), 'info');
  }

  /** Takes the lock from Claude (after the confirmation dialog). */
  async takeLock(): Promise<void> {
    this.report(await this.request({ t: 'lock', action: 'take' }));
  }

  /** "Give to Claude": releases the human lock. */
  async releaseLock(): Promise<void> {
    this.report(await this.request({ t: 'lock', action: 'release' }));
    this.toasts = this.toasts.filter((x) => x.kind !== 'request');
  }

  /** Takes a free lock explicitly (e.g. when a drag starts). */
  async acquireLock(): Promise<boolean> {
    if (this.lock.holder === 'human') return true;
    const ack = await this.request({ t: 'lock', action: 'acquire' });
    return ack.ok;
  }

  /** Tells the server the human is active (extends the human lock). Throttled. */
  touch(): void {
    const now = performance.now();
    if (now - this.lastTouch < 5000) return;
    this.lastTouch = now;
    this.conn?.send({ t: 'touch' });
  }

  /** Asks for a fresh snapshot (after a rejected local preview). */
  resync(): void {
    this.conn?.send({ t: 'resync' });
  }

  /** Changes the selection of this tab and shares it with the server. */
  select(ids: string[], how: 'set' | 'add' | 'toggle' = 'set'): void {
    let next: string[];
    if (how === 'set') next = [...ids];
    else if (how === 'add') next = [...this.selection, ...ids.filter((id) => !this.selection.includes(id))];
    else {
      next = [...this.selection];
      for (const id of ids) {
        const i = next.indexOf(id);
        if (i >= 0) next.splice(i, 1);
        else next.push(id);
      }
    }
    this.selection = next;
    this.conn?.send({ t: 'select', ids: next });
  }

  setMode(m: Mode): void {
    // Entity models have no display settings (they are drawn by Java code).
    if (m === 'display' && this.doc?.kind !== 'block' && this.doc?.kind !== 'item') return;
    this.mode = m;
  }

  // ---- camera commands (keyboard shortcuts -> viewport) ----

  viewCommand(c: ViewCommand): void {
    for (const fn of this.viewListeners) fn(c);
  }

  cameraPreset(p: CameraPreset): void {
    this.viewCommand({ type: 'preset', preset: p });
  }

  onViewCommand(fn: (c: ViewCommand) => void): () => void {
    this.viewListeners.add(fn);
    return () => this.viewListeners.delete(fn);
  }

  // ---- following Claude with the camera (viewport/follow.ts) ----

  /** Switches "Follow Claude" on or off (remembered). Switching it on shows Claude's latest change or render. */
  setFollow(on: boolean): void {
    this.follow = on;
    this.followPaused = false;
    saveFollow(on);
    if (on) this.viewCommand({ type: 'follow' });
  }

  /** The human moved the camera: following pauses while Claude holds the lock. */
  pauseFollow(): void {
    if (this.follow && !this.followPaused && this.lock.holder === 'claude') this.followPaused = true;
  }

  /** Ends a pause: shows Claude's latest change or render and follows again. */
  resumeFollow(): void {
    this.followPaused = false;
    this.viewCommand({ type: 'follow' });
  }

  /** Calls fn for every change Claude makes (an update, then the pixels it painted) and every render it looks at. */
  onClaudeChange(fn: (c: ClaudeChange) => void): () => void {
    this.claudeListeners.add(fn);
    return () => this.claudeListeners.delete(fn);
  }

  private emitClaude(c: ClaudeChange): void {
    for (const fn of this.claudeListeners) fn(c);
  }

  // ---- toasts ----

  notify(text: string, kind: Toast['kind'] = 'info', action?: Toast['action']): void {
    const id = this.toastId++;
    this.toasts = [...this.toasts, { id, kind, text, action }];
    if (kind !== 'request') setTimeout(() => this.dismiss(id), kind === 'error' ? 6000 : 3000);
  }

  dismiss(id: number): void {
    this.toasts = this.toasts.filter((x) => x.id !== id);
  }

  private request(body: Parameters<Connection['request']>[0]): Promise<AckMessage> {
    if (!this.conn) return Promise.resolve({ t: 'ack', id: 0, ok: false, error: { code: 'DISCONNECTED', message: 'not connected' } });
    return this.conn.request(body);
  }

  /** Shows a toast for a failed ack and returns it. */
  private report(ack: AckMessage, quietEmpty = false): AckMessage {
    if (!ack.ok && ack.error) {
      const code = ack.error.code;
      if (quietEmpty && (code === 'NOTHING_TO_UNDO' || code === 'NOTHING_TO_REDO')) return ack;
      const key = `error.${code}`;
      const msg = t(key);
      this.notify(msg !== key ? msg : `${code}: ${ack.error.message}`, 'error');
    }
    return ack;
  }
}

/** The editor of this page (one model per page). */
export const editor = new EditorState();
