// Tsumiki's in-chat viewer: an MCP App (see bridge.ts) that hosts like
// Claude Desktop show for every result of the render tool.
//
// The view first shows the image Claude saw. The newest view (state.ts,
// Election) then turns into a live 3D view: it reads the model with the
// app-only viewer tool (through the host) and asks again every second
// while it is on screen, so Claude's next changes show up in it. Older
// views keep their image, a record of how the model looked at each step.

import './viewer.css';
import { HostBridge, windowEndpoint, type CallToolResult, type DisplayMode, type HostCapabilities, type HostContext } from './bridge';
import { ViewerScene } from './scene';
import { Election, ELECTION_WAIT_MS, PAUSE_AFTER_MS, pollDelay, renderInfo, resultImage, resultText, viewerState, type Channel, type RenderInfo, type ViewerState } from './state';
import { strings, type StringKey } from './strings';

const VIEWER_TOOL = 'viewer';
const APP_INFO = { name: 'tsumiki-viewer', version: '1' };
const CHANNEL = 'tsumiki-viewer';

type Phase = 'waiting' | 'image' | 'live' | 'error';

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, parent?: HTMLElement): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.className = cls;
  parent?.append(e);
  return e;
}

function newChannel(): Channel | null {
  try {
    return typeof BroadcastChannel === 'function' ? (new BroadcastChannel(CHANNEL) as unknown as Channel) : null;
  } catch {
    return null;
  }
}

class Viewer {
  private t = strings(navigator.language);
  private readonly bridge = new HostBridge(windowEndpoint());
  private ctx: HostContext = {};
  private caps: HostCapabilities = {};

  private phase: Phase = 'waiting';
  private info: RenderInfo | null = null;
  private image: string | null = null;
  private note: { key: StringKey; detail?: string } | null = null;
  private scene: ViewerScene | null = null;
  private state: ViewerState | null = null;
  private since = '';
  private failures = 0;
  /** When the model last changed (or the live view started or resumed). */
  private changedAt = 0;
  /** No change for PAUSE_AFTER_MS: the view stopped asking until Resume. */
  private paused = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private polling = false;
  private onScreen = true;
  private readonly election = new Election(newChannel(), () => this.superseded());

  private readonly root = el('div', 'tv');
  private readonly title = el('span', 'tv-title');
  private readonly status = el('span', 'tv-status');
  private readonly resumeBtn = el('button', 'tv-btn');
  private readonly resetBtn = el('button', 'tv-btn');
  private readonly openBtn = el('button', 'tv-btn');
  private readonly fullBtn = el('button', 'tv-btn');
  private readonly stage = el('div', 'tv-stage');
  private readonly img = el('img', 'tv-image');
  private readonly canvas = el('canvas', 'tv-canvas');
  private readonly hint = el('div', 'tv-hint');
  private readonly message = el('div', 'tv-message');
  private lastSize = { width: 0, height: 0 };

  constructor(mount: HTMLElement) {
    const bar = el('div', 'tv-bar', this.root);
    const head = el('div', 'tv-head', bar);
    head.append(this.title, this.status);
    const actions = el('div', 'tv-actions', bar);
    actions.append(this.resumeBtn, this.resetBtn, this.openBtn, this.fullBtn);
    this.stage.append(this.img, this.canvas, this.hint, this.message);
    this.root.append(this.stage);
    mount.append(this.root);
    this.status.setAttribute('role', 'status');
    this.img.decoding = 'async';
    this.canvas.setAttribute('role', 'img');
    for (const b of [this.resumeBtn, this.resetBtn, this.openBtn, this.fullBtn]) b.type = 'button';
    this.resumeBtn.addEventListener('click', () => this.resume());
    this.resetBtn.addEventListener('click', () => this.scene?.reset());
    this.openBtn.addEventListener('click', () => void this.openEditor());
    this.fullBtn.addEventListener('click', () => void this.toggleFullscreen());
    // Inline, the wheel scrolls the chat; Ctrl or ⌘ with the wheel (and a
    // trackpad pinch) zooms. Fullscreen (Claude's side panel reports
    // fullscreen too), the wheel zooms.
    this.stage.addEventListener(
      'wheel',
      (e) => {
        if (!this.scene || this.fullscreen() || !(e.ctrlKey || e.metaKey)) return;
        this.scene.setWheelZoom(true);
        setTimeout(() => this.scene?.setWheelZoom(this.fullscreen()), 0);
      },
      { capture: true },
    );

    const b = this.bridge;
    b.on('ui/notifications/tool-result', (p) => this.onResult(p as CallToolResult));
    b.on('ui/notifications/tool-cancelled', () => this.fail('cancelled'));
    b.on('ui/notifications/host-context-changed', (p) => {
      this.ctx = { ...this.ctx, ...(p as HostContext) };
      this.applyContext();
    });
    b.handle('ui/resource-teardown', () => {
      this.stop();
      return {};
    });

    document.addEventListener('visibilitychange', () => this.visibilityChanged());
    new IntersectionObserver((entries) => {
      this.onScreen = entries.some((e) => e.isIntersecting);
      this.visibilityChanged();
    }).observe(this.root);
    new ResizeObserver(() => this.sendSize()).observe(this.root);
    this.update();
  }

  async start(): Promise<void> {
    try {
      const res = await this.bridge.connect(APP_INFO, { availableDisplayModes: ['inline', 'fullscreen'] });
      this.ctx = res.hostContext ?? {};
      this.caps = res.hostCapabilities ?? {};
      this.applyContext();
    } catch (err) {
      // Not inside an MCP Apps host (or it did not answer).
      console.warn('[tsumiki-viewer]', err);
    }
  }

  // ---- the render result ------------------------------------------------------

  private onResult(res: CallToolResult): void {
    if (!res || res.isError) {
      this.fail('renderFailed', resultText(res));
      return;
    }
    this.info = renderInfo(res);
    this.image = resultImage(res);
    this.phase = 'image';
    this.update();
    const info = this.info;
    if (!info) return;
    if (info.at > 0) {
      const id = String(this.ctx.toolInfo?.id ?? `${info.at}-${info.seq}-${Math.random().toString(36).slice(2)}`);
      this.election.join({ id, at: info.at, seq: info.seq });
    }
    setTimeout(() => {
      if (!this.election.superseded && this.phase === 'image') this.goLive();
    }, ELECTION_WAIT_MS);
  }

  private fail(key: StringKey, detail?: string): void {
    this.stopLive();
    this.phase = 'error';
    this.note = { key, detail };
    this.update();
  }

  // ---- the live view ------------------------------------------------------------

  private goLive(): void {
    if (!this.info) return;
    try {
      this.scene = new ViewerScene(this.stage, this.canvas);
    } catch (err) {
      console.warn('[tsumiki-viewer] no WebGL', err);
      this.note = { key: 'noWebGL' };
      this.update();
      return;
    }
    this.scene.setAngle(this.info.yaw, this.info.pitch);
    this.scene.setWheelZoom(this.fullscreen());
    this.phase = 'live';
    this.changedAt = Date.now();
    this.update();
    void this.poll();
  }

  /** A newer view took over: back to the image. */
  private superseded(): void {
    if (this.phase !== 'live') return;
    this.stopLive();
    this.phase = 'image';
    this.update();
  }

  private stopLive(): void {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.paused = false;
    this.scene?.dispose();
    this.scene = null;
    this.state = null;
    this.since = '';
  }

  private stop(): void {
    this.stopLive();
    this.election.close();
    this.bridge.close();
  }

  private visible(): boolean {
    return this.onScreen && document.visibilityState !== 'hidden';
  }

  private visibilityChanged(): void {
    if (this.phase === 'live' && !this.paused && this.visible() && this.timer === undefined) void this.poll();
  }

  private resume(): void {
    if (this.phase !== 'live' || !this.paused) return;
    this.paused = false;
    this.changedAt = Date.now();
    this.update();
    void this.poll();
  }

  /** Asks the viewer tool for changes; again after pollDelay while the view is live and on screen. */
  private async poll(): Promise<void> {
    if (this.polling || this.paused || this.phase !== 'live' || !this.info || !this.scene) return;
    clearTimeout(this.timer);
    this.timer = undefined;
    if (!this.visible()) return;
    this.polling = true;
    try {
      const st = viewerState(await this.bridge.callTool(VIEWER_TOOL, { model: this.info.model, since: this.since }));
      if (!st.unchanged && st.doc && this.scene) {
        await this.scene.setModel(st.doc, st.textures ?? {});
        this.state = st;
        this.since = st.version;
        this.changedAt = Date.now();
      }
      this.failures = 0;
    } catch (err) {
      this.failures++;
      if (this.failures === 1) console.warn('[tsumiki-viewer]', err);
    } finally {
      this.polling = false;
    }
    const quiet = Date.now() - this.changedAt;
    if (this.phase === 'live' && this.failures === 0 && quiet >= PAUSE_AFTER_MS) this.paused = true;
    this.update();
    if (this.phase === 'live' && !this.paused && this.visible()) this.timer = setTimeout(() => void this.poll(), pollDelay(this.failures, quiet));
  }

  // ---- buttons --------------------------------------------------------------------

  private async openEditor(): Promise<void> {
    const url = this.state?.editor;
    if (!url) return;
    try {
      await this.bridge.request('ui/open-link', { url });
    } catch (err) {
      console.warn('[tsumiki-viewer] open-link', err);
    }
  }

  private fullscreen(): boolean {
    return this.ctx.displayMode === 'fullscreen';
  }

  private canFullscreen(): boolean {
    return (this.ctx.availableDisplayModes ?? []).includes('fullscreen');
  }

  private canInline(): boolean {
    return (this.ctx.availableDisplayModes ?? ['inline']).includes('inline');
  }

  private async toggleFullscreen(): Promise<void> {
    const mode: DisplayMode = this.fullscreen() ? 'inline' : 'fullscreen';
    try {
      const res = await this.bridge.request<{ mode?: DisplayMode }>('ui/request-display-mode', { mode });
      this.ctx.displayMode = res?.mode ?? mode;
      this.applyContext();
    } catch (err) {
      console.warn('[tsumiki-viewer] display mode', err);
    }
  }

  // ---- host context and drawing -------------------------------------------------

  private applyContext(): void {
    const c = this.ctx;
    const html = document.documentElement;
    this.t = strings(c.locale ?? navigator.language);
    html.lang = (c.locale ?? navigator.language).toLowerCase().startsWith('ja') ? 'ja' : 'en';
    html.dataset.theme = c.theme === 'dark' ? 'dark' : 'light';
    for (const [k, v] of Object.entries(c.styles?.variables ?? {})) if (k.startsWith('--') && typeof v === 'string') html.style.setProperty(k, v);
    const fonts = c.styles?.css?.fonts;
    if (fonts && !document.getElementById('tv-host-fonts')) {
      const st = document.createElement('style');
      st.id = 'tv-host-fonts';
      st.textContent = fonts;
      document.head.append(st);
    }
    const full = this.fullscreen();
    this.root.dataset.mode = full ? 'fullscreen' : 'inline';
    const dims = c.containerDimensions;
    const fixed = full ? (dims?.height ?? dims?.maxHeight) : undefined;
    this.root.style.height = fixed ? `${fixed}px` : '';
    const inset = c.safeAreaInsets;
    this.root.style.padding = inset ? `${inset.top}px ${inset.right}px ${inset.bottom}px ${inset.left}px` : '';
    this.scene?.setWheelZoom(full);
    this.update();
  }

  private update(): void {
    const t = this.t;
    const live = this.phase === 'live';
    const loaded = live && this.state !== null;
    this.title.textContent = this.info?.model ?? t('title');

    let kind = '';
    let text = '';
    let tip = '';
    if (this.phase === 'image' && this.info) {
      if (this.election.superseded) {
        kind = 'past';
        text = t('past');
        tip = t('pastTitle');
      } else if (!this.note) {
        kind = 'loading';
        text = t('loading');
      }
    } else if (live && this.paused) {
      kind = 'paused';
      text = t('paused');
      tip = t('pausedTitle');
    } else if (live && this.failures > 0) {
      kind = 'offline';
      text = t('offline');
      tip = t('offlineTitle');
    } else if (live && !loaded) {
      kind = 'loading';
      text = t('loading');
    } else if (loaded) {
      kind = 'live';
      const parts = [t('live')];
      const lock = this.state?.lock;
      if (lock?.holder === 'claude') parts.push(lock.label ? `${t('claudeEditing')}${t('labelSep')}${lock.label}` : t('claudeEditing'));
      else if (lock?.holder === 'human') parts.push(t('humanEditing'));
      if (this.state && !this.state.saved) parts.push(t('unsaved'));
      text = parts.join(' · ');
      tip = t('liveTitle');
    }
    this.status.dataset.kind = kind;
    this.status.textContent = text;
    this.status.title = tip;
    this.status.hidden = text === '';

    this.resumeBtn.textContent = t('resume');
    this.resumeBtn.title = t('resumeTitle');
    this.resumeBtn.hidden = !(live && this.paused);
    this.resetBtn.textContent = t('reset');
    this.resetBtn.title = t('resetTitle');
    this.resetBtn.hidden = !loaded;
    this.openBtn.textContent = t('openEditor');
    this.openBtn.title = t('openEditorTitle');
    this.openBtn.hidden = !(loaded && this.state?.editor && this.caps.openLinks);
    // Expand while live; a view that is out of the conversation can always
    // go back (also after a newer view took over).
    const full = this.fullscreen();
    this.fullBtn.textContent = full ? t('exitFullscreen') : t('fullscreen');
    this.fullBtn.title = full ? t('exitFullscreenTitle') : t('fullscreenTitle');
    this.fullBtn.hidden = full ? !this.canInline() : !(live && this.canFullscreen());

    this.canvas.hidden = !loaded;
    this.canvas.setAttribute('aria-label', t('canvasLabel'));
    this.img.hidden = loaded || !this.image;
    if (this.image && this.img.getAttribute('src') !== this.image) this.img.src = this.image;
    this.img.alt = t('imageAlt');
    this.hint.hidden = !loaded;
    this.hint.textContent = this.fullscreen() ? t('hintFullscreen') : t('hint');

    let msg = '';
    if (this.phase === 'waiting') msg = t('waiting');
    else if (this.note) msg = this.note.detail ? `${t(this.note.key)}\n${this.note.detail}` : t(this.note.key);
    this.message.textContent = msg;
    this.message.hidden = msg === '';
    this.message.dataset.over = this.image && !this.img.hidden ? 'image' : '';
    this.sendSize();
  }

  /** Tells the host the view's height (the host sizes the frame to it inline). */
  private sendSize(): void {
    requestAnimationFrame(() => {
      const html = document.documentElement;
      const prev = html.style.height;
      html.style.height = 'max-content';
      const height = Math.ceil(html.getBoundingClientRect().height);
      html.style.height = prev;
      const width = Math.ceil(window.innerWidth);
      if (width === this.lastSize.width && height === this.lastSize.height) return;
      this.lastSize = { width, height };
      this.bridge.notify('ui/notifications/size-changed', { width, height });
    });
  }
}

const viewer = new Viewer(document.getElementById('app')!);
void viewer.start();
