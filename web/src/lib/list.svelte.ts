// State of the model list page (/): the models of the workspace and the
// "new model" form.

import { Connection, type ConnectionStatus } from './connection';
import type { Kind, ModelInfo } from './types';

/** A request the server refused (or could not send): the error code and message. */
export class RequestError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(`${code}: ${message}`);
    this.name = 'RequestError';
    this.code = code;
  }
}

export class ListState {
  models = $state.raw<ModelInfo[]>([]);
  status = $state<ConnectionStatus>('connecting');
  loaded = $state(false);
  private conn: Connection | null = null;

  connect(): void {
    this.conn = new Connection(
      (m) => {
        if (m.t === 'models') {
          this.models = m.models;
          this.loaded = true;
        }
      },
      (s) => (this.status = s),
      () => this.conn!.send({ t: 'list' }),
    );
    this.conn.connect();
  }

  disconnect(): void {
    this.conn?.close();
  }

  /** Asks the server for the list again. */
  refresh(): void {
    this.conn?.send({ t: 'list' });
  }

  /** Creates a model; resolves with its ID, or rejects with a RequestError. */
  async create(kind: Kind, name: string, textureSize?: [number, number]): Promise<string> {
    if (!this.conn) throw new RequestError('DISCONNECTED', 'not connected');
    const ack = await this.conn.request({ t: 'create', kind, name, texture_size: textureSize });
    if (!ack.ok) throw new RequestError(ack.error?.code ?? 'INTERNAL', ack.error?.message ?? 'failed');
    return ack.result?.model ?? `${kind}/${name}`;
  }
}

export const list = new ListState();
