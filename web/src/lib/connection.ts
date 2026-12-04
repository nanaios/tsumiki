// WebSocket connection to the resident process (/ws), with automatic
// reconnection and request/acknowledgement matching.

import type { AckMessage, ClientMessage, ServerMessage } from './types';

export type ConnectionStatus = 'connecting' | 'open' | 'closed';

type Pending = { resolve: (a: AckMessage) => void };

/** Messages that carry an `id` and are answered by an `ack`. */
type RequestMessage = Extract<ClientMessage, { id: number }>;
/** A request without its id (the connection assigns one). */
export type RequestBody = RequestMessage extends infer M ? (M extends { id: number } ? Omit<M, 'id'> : never) : never;

export class Connection {
  private ws: WebSocket | null = null;
  private nextId = 1;
  private pending = new Map<number, Pending>();
  private retry = 0;
  private closedByUser = false;
  private timer: ReturnType<typeof setTimeout> | null = null;

  constructor(
    private readonly onMessage: (m: ServerMessage) => void,
    private readonly onStatus: (s: ConnectionStatus) => void,
    /** Called after every (re)connection; send hello/list here. */
    private readonly onOpen: () => void,
  ) {}

  connect(): void {
    this.closedByUser = false;
    this.open();
  }

  close(): void {
    this.closedByUser = true;
    if (this.timer) clearTimeout(this.timer);
    this.ws?.close();
  }

  get isOpen(): boolean {
    return this.ws?.readyState === WebSocket.OPEN;
  }

  /** Sends a message without waiting for an answer. Dropped while disconnected. */
  send(msg: ClientMessage): void {
    if (this.isOpen) this.ws!.send(JSON.stringify(msg));
  }

  /** Sends a request and resolves with its ack (ok=false with code DISCONNECTED when the connection drops). */
  request(body: RequestBody): Promise<AckMessage> {
    const id = this.nextId++;
    const msg = { ...body, id } as RequestMessage;
    return new Promise<AckMessage>((resolve) => {
      if (!this.isOpen) {
        resolve({ t: 'ack', id, ok: false, error: { code: 'DISCONNECTED', message: 'not connected' } });
        return;
      }
      this.pending.set(id, { resolve });
      this.ws!.send(JSON.stringify(msg));
    });
  }

  private open(): void {
    this.onStatus('connecting');
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(`${proto}://${location.host}/ws`);
    this.ws = ws;
    ws.onopen = () => {
      this.retry = 0;
      this.onStatus('open');
      this.onOpen();
    };
    ws.onmessage = (ev) => {
      let msg: ServerMessage;
      try {
        msg = JSON.parse(ev.data as string) as ServerMessage;
      } catch {
        return;
      }
      if (msg.t === 'ack') {
        const p = this.pending.get(msg.id);
        if (p) {
          this.pending.delete(msg.id);
          p.resolve(msg);
        }
      }
      this.onMessage(msg);
    };
    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.ws = null;
      for (const [id, p] of this.pending) {
        p.resolve({ t: 'ack', id, ok: false, error: { code: 'DISCONNECTED', message: 'connection lost' } });
      }
      this.pending.clear();
      this.onStatus('closed');
      if (!this.closedByUser) {
        const delay = Math.min(5000, 500 * 2 ** this.retry++);
        this.timer = setTimeout(() => this.open(), delay);
      }
    };
    ws.onerror = () => {
      // onclose follows.
    };
  }
}

/** A random ID for this browser tab. */
export function newClientId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID();
  return Math.random().toString(36).slice(2) + Date.now().toString(36);
}
