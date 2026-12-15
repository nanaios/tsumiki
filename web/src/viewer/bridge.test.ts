import { afterEach, describe, expect, it, vi } from 'vitest';
import { HostBridge, PROTOCOL_VERSION, RpcError, type Endpoint } from './bridge';

/** An endpoint whose host side the test plays. */
function fakeHost() {
  const sent: Record<string, unknown>[] = [];
  let listener: ((m: unknown) => void) | null = null;
  const ep: Endpoint = {
    post: (m) => sent.push(m as Record<string, unknown>),
    listen: (fn) => {
      listener = fn;
      return () => {
        listener = null;
      };
    },
  };
  return {
    ep,
    sent,
    send: (m: unknown) => listener?.(m),
    get listening() {
      return listener !== null;
    },
  };
}

const flush = () => new Promise((r) => setTimeout(r, 0));

afterEach(() => {
  vi.useRealTimers();
});

describe('HostBridge', () => {
  it('connects with ui/initialize, then ui/notifications/initialized', async () => {
    const h = fakeHost();
    const b = new HostBridge(h.ep);
    const done = b.connect({ name: 'v', version: '1' }, { availableDisplayModes: ['inline'] });
    expect(h.sent).toEqual([
      { jsonrpc: '2.0', id: 1, method: 'ui/initialize', params: { appInfo: { name: 'v', version: '1' }, appCapabilities: { availableDisplayModes: ['inline'] }, protocolVersion: PROTOCOL_VERSION } },
    ]);
    h.send({ jsonrpc: '2.0', id: 1, result: { protocolVersion: PROTOCOL_VERSION, hostCapabilities: { openLinks: {} }, hostContext: { theme: 'dark' } } });
    const res = await done;
    expect(res.hostContext?.theme).toBe('dark');
    expect(h.sent[1]).toEqual({ jsonrpc: '2.0', method: 'ui/notifications/initialized', params: {} });
  });

  it('matches answers to requests and turns errors into RpcError', async () => {
    const h = fakeHost();
    const b = new HostBridge(h.ep);
    const a = b.callTool('viewer', { model: 'entity/wolf' });
    const c = b.request('ui/open-link', { url: 'http://127.0.0.1:47300/' });
    expect(h.sent.map((m) => [m.id, m.method])).toEqual([
      [1, 'tools/call'],
      [2, 'ui/open-link'],
    ]);
    expect(h.sent[0].params).toEqual({ name: 'viewer', arguments: { model: 'entity/wolf' } });
    h.send({ jsonrpc: '2.0', id: 2, error: { code: -32000, message: 'Invalid URL' } });
    h.send({ jsonrpc: '2.0', id: 1, result: { content: [{ type: 'text', text: 'ok' }] } });
    await expect(a).resolves.toEqual({ content: [{ type: 'text', text: 'ok' }] });
    const err = await c.catch((e: unknown) => e);
    expect(err).toBeInstanceOf(RpcError);
    expect((err as RpcError).code).toBe(-32000);
    expect((err as RpcError).message).toBe('Invalid URL');
  });

  it('ignores what is not JSON-RPC 2.0 and answers it never sent', async () => {
    const h = fakeHost();
    const b = new HostBridge(h.ep);
    const seen: unknown[] = [];
    b.on('ui/notifications/tool-result', (p) => seen.push(p));
    h.send('hello');
    h.send({ method: 'ui/notifications/tool-result', params: { a: 1 } });
    h.send({ jsonrpc: '2.0', id: 99, result: {} });
    h.send({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: { b: 2 } });
    await flush();
    expect(seen).toEqual([{ b: 2 }]);
    expect(h.sent).toEqual([]);
  });

  it("answers the host's requests: ping, handlers, and unknown methods", async () => {
    const h = fakeHost();
    const b = new HostBridge(h.ep);
    let torn = false;
    b.handle('ui/resource-teardown', () => {
      torn = true;
      return {};
    });
    b.handle('boom', () => {
      throw new Error('broken');
    });
    h.send({ jsonrpc: '2.0', id: 'p1', method: 'ping' });
    h.send({ jsonrpc: '2.0', id: 7, method: 'ui/resource-teardown', params: {} });
    h.send({ jsonrpc: '2.0', id: 8, method: 'ui/unknown' });
    h.send({ jsonrpc: '2.0', id: 9, method: 'boom' });
    await flush();
    expect(torn).toBe(true);
    const byId = (m: Record<string, unknown>) => String(m.id);
    expect([...h.sent].sort((a, b) => byId(a).localeCompare(byId(b)))).toEqual([
      { jsonrpc: '2.0', id: 7, result: {} },
      { jsonrpc: '2.0', id: 8, error: { code: -32601, message: 'Method not found: ui/unknown' } },
      { jsonrpc: '2.0', id: 9, error: { code: -32603, message: 'broken' } },
      { jsonrpc: '2.0', id: 'p1', result: {} },
    ]);
  });

  it('times out, and close rejects what is pending and stops listening', async () => {
    vi.useFakeTimers();
    const h = fakeHost();
    const b = new HostBridge(h.ep, 1000);
    const late = b.request('tools/call', {});
    vi.advanceTimersByTime(1001);
    await expect(late).rejects.toThrow('no answer from the host');
    const open = b.request('tools/call', {});
    b.close();
    await expect(open).rejects.toThrow('closed');
    expect(h.listening).toBe(false);
    await expect(b.request('x')).rejects.toThrow('closed');
  });
});
