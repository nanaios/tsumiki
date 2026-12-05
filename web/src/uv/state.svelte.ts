// UI state of the UV / texture panel that is shared between its components
// and the painting engine (web/src/lib/paint.ts). Not part of the model:
// nothing here is sent to the server.

import type { Dir } from '../lib/types';

export interface UVState {
  /** The rectangle tool draws filled rectangles instead of 1 px outlines. */
  fillShapes: boolean;
  /** The cube whose face the face controls work on ("" = the first selected cube). */
  activeCube: string;
  /** The face of activeCube the face controls work on ("all" = all six). */
  activeDir: Dir | 'all';
}

export const uvState: UVState = $state({
  fillShapes: false,
  activeCube: '',
  activeDir: 'north',
});
