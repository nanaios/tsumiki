// The viewer's logic that needs no DOM: reading the render result and the
// viewer tool's answers (their structuredContent mirrors Go's renderInfo and
// viewerState in internal/mcpserver/apps.go), choosing the live view, and
// the polling delays.

import type { Doc } from '../lib/types';
import type { CallToolResult } from './bridge';

/** What a render result tells the viewer (Go renderInfo). */
export interface RenderInfo {
  model: string;
  kind: string;
  view: string;
  show: string;
  /** The render's camera; missing for the UV sheet. */
  yaw?: number;
  pitch?: number;
  /** Order of the renders (Unix ms, then a counter of the process). */
  at: number;
  seq: number;
}

/** The viewer tool's answer (Go viewerState). */
export interface ViewerState {
  model: string;
  version: string;
  rev: number;
  unchanged: boolean;
  doc?: Doc;
  /** Texture ID -> base64 PNG. */
  textures?: Record<string, string>;
  lock?: { holder: string; label: string };
  saved?: boolean;
  editor?: string;
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function num(v: unknown): number | undefined {
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
}

function str(v: unknown): string {
  return typeof v === 'string' ? v : '';
}

/** The text blocks of a result, joined by newlines. */
export function resultText(res: CallToolResult | null | undefined): string {
  return (res?.content ?? [])
    .filter((c) => c.type === 'text' && typeof c.text === 'string')
    .map((c) => c.text as string)
    .join('\n');
}

/** The first image of a result as a data URL, or null. */
export function resultImage(res: CallToolResult | null | undefined): string | null {
  const img = (res?.content ?? []).find((c) => c.type === 'image' && typeof c.data === 'string' && c.data !== '');
  if (!img) return null;
  return `data:${img.mimeType || 'image/png'};base64,${img.data}`;
}

/** Every Tsumiki result about a model starts with "[<model id>] ". */
export function modelOfText(text: string): string {
  const m = /^\[([^\]\n]+)\] /.exec(text);
  return m ? m[1] : '';
}

/**
 * What a render result tells the viewer: its structuredContent, or (from a
 * host that drops it) the model ID of the text, with no camera and no order.
 * Null for an error result or one without a model.
 */
export function renderInfo(res: CallToolResult | null | undefined): RenderInfo | null {
  if (!res || res.isError) return null;
  const sc = res.structuredContent;
  if (isObject(sc) && typeof sc.model === 'string' && sc.model !== '') {
    const yaw = num(sc.yaw);
    const pitch = num(sc.pitch);
    const info: RenderInfo = { model: sc.model, kind: str(sc.kind), view: str(sc.view), show: str(sc.show), at: num(sc.at) ?? 0, seq: num(sc.seq) ?? 0 };
    if (yaw !== undefined && pitch !== undefined) {
      info.yaw = yaw;
      info.pitch = pitch;
    }
    return info;
  }
  const model = modelOfText(resultText(res));
  return model ? { model, kind: '', view: '', show: '', at: 0, seq: 0 } : null;
}

/** Reads the viewer tool's answer; throws an Error with the tool's text when it failed or is malformed. */
export function viewerState(res: CallToolResult): ViewerState {
  if (res.isError) throw new Error(resultText(res) || 'the viewer tool failed');
  const sc = res.structuredContent;
  if (!isObject(sc) || typeof sc.model !== 'string' || typeof sc.version !== 'string') throw new Error('the viewer tool sent no state');
  const st: ViewerState = { model: sc.model, version: sc.version, rev: num(sc.rev) ?? 0, unchanged: sc.unchanged === true };
  if (st.unchanged) return st;
  const doc = sc.doc;
  if (!isObject(doc) || !isObject(doc.cubes) || !isObject(doc.groups) || !Array.isArray(doc.root) || !Array.isArray(doc.textures)) {
    throw new Error('the viewer tool sent no model');
  }
  st.doc = doc as unknown as Doc;
  st.textures = {};
  if (isObject(sc.textures)) for (const [id, b64] of Object.entries(sc.textures)) if (typeof b64 === 'string') st.textures[id] = b64;
  if (isObject(sc.lock)) st.lock = { holder: str(sc.lock.holder), label: str(sc.lock.label) };
  st.saved = sc.saved === true;
  if (typeof sc.editor === 'string' && /^https?:\/\//.test(sc.editor)) st.editor = sc.editor;
  return st;
}

// ---- the live view ----------------------------------------------------------
//
// Every render call puts a new view into the chat, and hosts keep the old
// ones. Only the newest view stays live (the 3D view that follows the
// model); the others show the image of their render. The views of one
// connector share an origin, so they find each other on a BroadcastChannel
// (the pattern Claude's documentation describes for superseding older
// views). The order comes from the server (at, seq), which is the same
// when a conversation is opened again, whatever order the views mount in.

/** A view's place in the order: the render's time and number, then the view's ID. */
export interface Ticket {
  id: string;
  at: number;
  seq: number;
}

/** Whether ticket a is newer than b. */
export function newer(a: Ticket, b: Ticket): boolean {
  if (a.at !== b.at) return a.at > b.at;
  if (a.seq !== b.seq) return a.seq > b.seq;
  return a.id > b.id;
}

/** A message channel shared by the views (a BroadcastChannel, or a fake in the tests). */
export interface Channel {
  postMessage(message: unknown): void;
  onmessage: ((ev: { data: unknown }) => void) | null;
  close(): void;
}

function isTicket(v: unknown): v is Ticket {
  return isObject(v) && typeof v.id === 'string' && typeof v.at === 'number' && typeof v.seq === 'number';
}

/**
 * Finds out whether a newer view exists. join() announces this view; every
 * view answers an announcement with its own ticket, so each one learns of
 * all the others. Once superseded, a view stays superseded.
 */
export class Election {
  private ticket: Ticket | null = null;
  superseded = false;

  constructor(
    private readonly channel: Channel | null,
    private readonly onSuperseded: () => void,
  ) {
    if (channel) channel.onmessage = (ev) => this.receive(ev.data);
  }

  join(ticket: Ticket): void {
    this.ticket = ticket;
    this.channel?.postMessage({ type: 'hello', ticket });
  }

  close(): void {
    if (this.channel) {
      this.channel.onmessage = null;
      this.channel.close();
    }
  }

  private receive(data: unknown): void {
    if (!isObject(data) || !isTicket(data.ticket) || !this.ticket) return;
    const other = data.ticket;
    if (other.id === this.ticket.id) return;
    if (data.type === 'hello') this.channel?.postMessage({ type: 'here', ticket: this.ticket });
    if (!this.superseded && newer(other, this.ticket)) {
      this.superseded = true;
      this.onSuperseded();
    }
  }
}

/** How long a view waits for newer views to answer before it goes live (ms). */
export const ELECTION_WAIT_MS = 300;

/** After this long without a change the live view stops asking (it keeps the model and Tsumiki busy otherwise). */
export const PAUSE_AFTER_MS = 30 * 60_000;

/**
 * The polling delay (ms): every second while the model changes, then less
 * often the longer it stays the same (3 s after a minute, 10 s after ten),
 * and after failures longer each time (up to 15 s).
 */
export function pollDelay(failures: number, sinceChangeMs: number): number {
  if (failures > 0) return Math.min(15_000, 1000 * 2 ** Math.min(failures, 4));
  if (sinceChangeMs < 60_000) return 1000;
  if (sinceChangeMs < 10 * 60_000) return 3000;
  return 10_000;
}
