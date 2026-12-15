// The view's side of MCP Apps (the io.modelcontextprotocol/ui extension,
// spec 2026-01-26): JSON-RPC 2.0 over postMessage with the host that shows
// the view in a sandboxed frame. Only what the viewer uses is here; the
// official SDK (@modelcontextprotocol/ext-apps) has the whole surface.
//
// The handshake: the view sends ui/initialize (appInfo, appCapabilities,
// protocolVersion), the host answers with its capabilities and context,
// the view sends ui/notifications/initialized. Only then does the host send
// the tool's input and result (ui/notifications/tool-input, tool-result) and
// later context changes. The view calls the server's tools through the host
// (tools/call), and answers the host's requests (ping, ui/resource-teardown).
//
// Like the SDK, messages go to window.parent with the target "*" (the
// sandbox's origin is the host's choice) and only messages whose source is
// window.parent are read.

export const PROTOCOL_VERSION = '2026-01-26';

/** Where messages go and come from (windowEndpoint, or a fake in the tests). */
export interface Endpoint {
  post(message: unknown): void;
  /** Calls fn with every message from the host; returns a function that stops. */
  listen(fn: (message: unknown) => void): () => void;
}

export function windowEndpoint(win: Window = window, parent: Window = window.parent): Endpoint {
  return {
    post: (message) => parent.postMessage(message, '*'),
    listen: (fn) => {
      const h = (e: MessageEvent) => {
        if (e.source === parent) fn(e.data);
      };
      win.addEventListener('message', h);
      return () => win.removeEventListener('message', h);
    },
  };
}

export type DisplayMode = 'inline' | 'fullscreen' | 'pip';

/** The parts of the host context the viewer reads (McpUiHostContext). */
export interface HostContext {
  theme?: 'light' | 'dark';
  styles?: { variables?: Record<string, string | undefined>; css?: { fonts?: string } };
  displayMode?: DisplayMode;
  availableDisplayModes?: DisplayMode[];
  containerDimensions?: { height?: number; maxHeight?: number; width?: number; maxWidth?: number };
  locale?: string;
  toolInfo?: { id?: string | number; tool?: { name?: string } };
  safeAreaInsets?: { top: number; right: number; bottom: number; left: number };
  [key: string]: unknown;
}

/** The parts of the host capabilities the viewer reads (McpUiHostCapabilities). */
export interface HostCapabilities {
  openLinks?: object;
  serverTools?: { listChanged?: boolean };
  [key: string]: unknown;
}

export interface InitializeResult {
  protocolVersion: string;
  hostInfo?: { name: string; version: string };
  hostCapabilities?: HostCapabilities;
  hostContext?: HostContext;
}

export interface ContentBlock {
  type: string;
  text?: string;
  data?: string;
  mimeType?: string;
}

export interface CallToolResult {
  content?: ContentBlock[];
  structuredContent?: unknown;
  isError?: boolean;
}

/** A JSON-RPC error answer. */
export class RpcError extends Error {
  constructor(
    readonly code: number,
    message: string,
    readonly data?: unknown,
  ) {
    super(message);
    this.name = 'RpcError';
  }
}

type Id = string | number;

interface Pending {
  resolve: (v: unknown) => void;
  reject: (e: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

export class HostBridge {
  private nextId = 1;
  private readonly pending = new Map<Id, Pending>();
  private readonly notes = new Map<string, (params: unknown) => void>();
  private readonly handlers = new Map<string, (params: unknown) => unknown>();
  private readonly stop: () => void;
  private closed = false;

  constructor(
    private readonly ep: Endpoint,
    private readonly timeoutMs = 30_000,
  ) {
    this.stop = ep.listen((m) => this.receive(m));
    this.handle('ping', () => ({}));
  }

  /** Handles a notification from the host (the last handler set wins). */
  on(method: string, fn: (params: unknown) => void): void {
    this.notes.set(method, fn);
  }

  /** Answers a request from the host with fn's result (or its error). */
  handle(method: string, fn: (params: unknown) => unknown): void {
    this.handlers.set(method, fn);
  }

  /** Sends a request and resolves with its result; rejects with RpcError, or an Error on timeout. */
  request<T>(method: string, params?: unknown, timeoutMs = this.timeoutMs): Promise<T> {
    if (this.closed) return Promise.reject(new Error('the bridge is closed'));
    const id = this.nextId++;
    return new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`${method}: no answer from the host`));
      }, timeoutMs);
      this.pending.set(id, { resolve: resolve as (v: unknown) => void, reject, timer });
      this.ep.post(params === undefined ? { jsonrpc: '2.0', id, method } : { jsonrpc: '2.0', id, method, params });
    });
  }

  notify(method: string, params?: unknown): void {
    if (this.closed) return;
    this.ep.post(params === undefined ? { jsonrpc: '2.0', method } : { jsonrpc: '2.0', method, params });
  }

  /** The handshake: ui/initialize, then ui/notifications/initialized. */
  async connect(appInfo: { name: string; version: string }, appCapabilities: Record<string, unknown>): Promise<InitializeResult> {
    const res = await this.request<InitializeResult>('ui/initialize', { appInfo, appCapabilities, protocolVersion: PROTOCOL_VERSION });
    if (!isObject(res)) throw new Error('ui/initialize: the host sent no result');
    this.notify('ui/notifications/initialized', {});
    return res;
  }

  /** Calls a tool of the view's MCP server through the host. */
  callTool(name: string, args: Record<string, unknown>, timeoutMs?: number): Promise<CallToolResult> {
    return this.request<CallToolResult>('tools/call', { name, arguments: args }, timeoutMs);
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.stop();
    for (const p of this.pending.values()) {
      clearTimeout(p.timer);
      p.reject(new Error('the bridge is closed'));
    }
    this.pending.clear();
  }

  private receive(m: unknown): void {
    if (this.closed || !isObject(m) || m.jsonrpc !== '2.0') return;
    const id = m.id as Id | undefined | null;
    if (typeof m.method === 'string') {
      if (id === undefined || id === null) {
        this.notes.get(m.method)?.(m.params);
        return;
      }
      this.answer(id, m.method, m.params);
      return;
    }
    if (id === undefined || id === null) return;
    const p = this.pending.get(id);
    if (!p) return;
    this.pending.delete(id);
    clearTimeout(p.timer);
    if (isObject(m.error)) {
      const e = m.error;
      p.reject(new RpcError(typeof e.code === 'number' ? e.code : -32603, typeof e.message === 'string' ? e.message : 'error', e.data));
    } else {
      p.resolve(m.result);
    }
  }

  private answer(id: Id, method: string, params: unknown): void {
    const fn = this.handlers.get(method);
    if (!fn) {
      this.ep.post({ jsonrpc: '2.0', id, error: { code: -32601, message: `Method not found: ${method}` } });
      return;
    }
    Promise.resolve()
      .then(() => fn(params))
      .then(
        (result) => this.ep.post({ jsonrpc: '2.0', id, result: result ?? {} }),
        (err: unknown) => this.ep.post({ jsonrpc: '2.0', id, error: { code: -32603, message: err instanceof Error ? err.message : String(err) } }),
      );
  }
}
