// UI strings of the 3D viewport in Japanese and English. The language
// follows lib/i18n's `lang`; both tables must have the same keys and the
// same {placeholders} (checked by strings.test.ts).

import { lang } from '../lib/i18n';

const ja = {
  noWebGL: 'このブラウザでは WebGL2 を使えないため、3D ビューを表示できません。',
  contextLost: '3D 表示が一時的に使えなくなりました。復帰を待っています…',
  entityCubeRotate: 'エンティティのキューブは回転できません。親のグループを回転してください',
  blockGroupRotate: 'ブロックとアイテムのグループは回転できません。キューブを回転してください',
  lockFailed: '編集権を取れなかったため、操作を取り消しました',
  noFaceTexture: 'この面にはテクスチャがありません',
  move: '{target} を移動',
  resize: '{target} のサイズを変更',
  rotate: '{target} を回転',
  pivot: '{target} の原点を移動',
  parts: '{n} 個のパーツ',
  listSep: '、',
};

export type StringKey = keyof typeof ja;

const en: Record<StringKey, string> = {
  noWebGL: 'The 3D view needs WebGL2, which this browser cannot provide.',
  contextLost: 'The 3D view was interrupted. Waiting for it to come back…',
  entityCubeRotate: 'Entity cubes cannot rotate. Rotate their group instead.',
  blockGroupRotate: 'Groups of block and item models cannot rotate. Rotate a cube instead.',
  lockFailed: 'Could not get the lock, so the change was undone.',
  noFaceTexture: 'This face has no texture.',
  move: 'Move {target}',
  resize: 'Resize {target}',
  rotate: 'Rotate {target}',
  pivot: 'Move pivot of {target}',
  parts: '{n} parts',
  listSep: ', ',
};

const table: Record<StringKey, string> = lang === 'ja' ? ja : en;

/** Returns the viewport string for key in the UI language, with {name} placeholders filled. */
export function tr(key: StringKey, vars?: Record<string, string | number>): string {
  let s = table[key] ?? en[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return s;
}

/** For tests: both tables. */
export const _tables: { ja: Record<StringKey, string>; en: Record<StringKey, string> } = { ja, en };
