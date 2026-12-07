// UI strings of the UV / texture panel and of the painting engine
// (web/src/lib/paint.ts), in Japanese and English. The language follows
// `lang` from ../lib/i18n. Use {name} placeholders.

import { lang } from '../lib/i18n';

const ja = {
  // texture bar
  'texture.label': 'テクスチャ',
  'texture.none': 'このモデルにはまだテクスチャがありません',
  'texture.noDoc': '読み込み中…',
  'texture.loading': 'テクスチャを読み込み中…',
  'texture.create': '+ テクスチャ',
  'texture.createTitle': '新しいテクスチャ',
  'texture.createHint': 'テクスチャを作成',
  'texture.name': '名前',
  'texture.width': '幅',
  'texture.height': '高さ',
  'texture.resize': 'サイズ変更',
  'texture.resizeTitle': '{tex} のサイズ変更',
  'texture.modeCanvas': 'キャンバス（左上を固定して切り取り・拡張）',
  'texture.modeScale': '拡大縮小（ニアレストネイバー）',
  'texture.uvSpace': 'UV の大きさ（texture_size）も {w}×{h} にする',
  'texture.nameInvalid': '名前は英小文字、数字、_ - . だけで付けてください',
  'texture.nameTaken': '同じ名前のテクスチャがすでにあります',
  'texture.sizeInvalid': '幅と高さは 1〜4096 の整数にしてください',
  'common.create': '作成',
  'common.apply': '適用',
  'common.cancel': 'キャンセル',
  'common.add': '追加',

  // canvas
  'panel.label': 'UV とテクスチャ',
  'view.fit': '全体を表示',
  'view.uvSpace': 'UV {w}×{h}',
  'view.imageSize': '{w}×{h} px',
  'view.readOnly': 'Claude が編集中のため描けません',
  'view.hintEdit': 'ホイールで拡大縮小、右か中ボタンのドラッグで移動',
  'view.hintPaint': 'ホイールで拡大縮小、中ボタンのドラッグで移動。右ボタンはサブの色で描きます',

  // colors and palette
  'color.primary': 'メインの色（左クリック）',
  'color.secondary': 'サブの色（右クリック）',
  'color.opacity': '不透明度',
  'color.swap': 'メインとサブの色を入れ替え',
  'palette.title': 'パレット',
  'palette.add': '今のメインの色をパレットに追加',
  'palette.namePlaceholder': '色の名前',
  'palette.nameInvalid': '色の名前は英小文字で始め、英小文字・数字・_ だけ（32 文字まで）にしてください',
  'palette.chip': '{name} {color}（クリックでメイン、右クリックでサブ）',

  // paint tools
  'tool.pen': 'ペン (B)',
  'tool.eraser': '消しゴム (E)',
  'tool.fill': '塗りつぶし (F)',
  'tool.gradient': 'グラデーション。同じ色の範囲を、ドラッグした向きにメインの色からサブの色へ（右ボタンで逆）。Shift で 45° 刻み',
  'tool.picker': 'スポイト (K)。描画中に Alt を押しても拾えます',
  'tool.line': '直線 (U)。Shift で 45° 刻み',
  'tool.rect': '矩形 (U)。Shift で正方形',
  'tool.fillShapes': '矩形を塗りつぶす',
  'tool.brushSize': 'ブラシの大きさ',
  'tool.group': '描画の道具',

  // UV editing
  'uv.auto': 'UV 自動配置',
  'uv.autoSelected': '選択中のキューブの UV を自動で配置し直します',
  'uv.autoAll': 'すべてのキューブの UV を自動で配置し直します',
  'uv.face': '面',
  'uv.faceAll': '全面',
  'uv.texture': 'テクスチャ',
  'uv.textureNone': '（なし）',
  'uv.rotation': '回転',
  'uv.mixed': '（混在）',
  'uv.selectHint': 'キューブを選ぶと UV を編集できます',
  'uv.boxHint': 'ドラッグで UV の位置を移動（1 px 単位）',
  'uv.faceHint': 'ドラッグで移動、角で大きさを変更（Shift で 0.25 単位）',
  'uv.notBoxTexture': 'エンティティのモデルは最初のテクスチャだけを使います',
  'uv.noCubes': 'このモデルにはまだキューブがありません',
  'uv.lockFailed': '編集権を取れなかったため、UV の変更を取り消しました',

  // operation labels (shown in the history and to Claude)
  'label.pen': '{tex} にペンで描画',
  'label.eraser': '{tex} を消しゴムで消去',
  'label.fill': '{tex} を塗りつぶし',
  'label.gradient': '{tex} にグラデーションを描画',
  'label.line': '{tex} に直線を描画',
  'label.rect': '{tex} に矩形を描画',
  'label.createTexture': 'テクスチャ {name} を作成',
  'label.resizeTexture': '{tex} を {w}×{h} にサイズ変更',
  'label.paletteAdd': '{tex} のパレットに {name} を追加',
  'label.moveUV': '{target} の UV を移動',
  'label.resizeUV': '{target} の UV を変更',
  'label.autoUV': '{target} の UV を自動配置',
  'label.faceTexture': '{target} のテクスチャを {tex} に変更',
  'label.faceTextureNone': '{target} のテクスチャを外す',
  'label.faceRotation': '{target} の UV を {deg}° 回転',
  'label.cubes': '{n} 個のキューブ',
  'label.allCubes': 'すべてのキューブ',
} as const;

export type StrKey = keyof typeof ja;

const en: Record<StrKey, string> = {
  'texture.label': 'Texture',
  'texture.none': 'This model has no texture yet',
  'texture.noDoc': 'Loading…',
  'texture.loading': 'Loading the texture…',
  'texture.create': '+ Texture',
  'texture.createTitle': 'New texture',
  'texture.createHint': 'Create a texture',
  'texture.name': 'Name',
  'texture.width': 'Width',
  'texture.height': 'Height',
  'texture.resize': 'Resize',
  'texture.resizeTitle': 'Resize {tex}',
  'texture.modeCanvas': 'Canvas (keep the top-left, crop or extend)',
  'texture.modeScale': 'Scale (nearest neighbour)',
  'texture.uvSpace': 'Also set the UV space (texture_size) to {w}×{h}',
  'texture.nameInvalid': 'Use only lowercase letters, digits, _ - and .',
  'texture.nameTaken': 'A texture with that name already exists',
  'texture.sizeInvalid': 'Width and height must be whole numbers from 1 to 4096',
  'common.create': 'Create',
  'common.apply': 'Apply',
  'common.cancel': 'Cancel',
  'common.add': 'Add',

  'panel.label': 'UV and texture',
  'view.fit': 'Fit to panel',
  'view.uvSpace': 'UV {w}×{h}',
  'view.imageSize': '{w}×{h} px',
  'view.readOnly': 'Claude is editing; painting is disabled',
  'view.hintEdit': 'Wheel: zoom. Right or middle drag: pan',
  'view.hintPaint': 'Wheel: zoom. Middle drag: pan. The right button paints with the secondary color',

  'color.primary': 'Primary color (left button)',
  'color.secondary': 'Secondary color (right button)',
  'color.opacity': 'Opacity',
  'color.swap': 'Swap primary and secondary colors',
  'palette.title': 'Palette',
  'palette.add': 'Add the primary color to the palette',
  'palette.namePlaceholder': 'color name',
  'palette.nameInvalid': 'Color names start with a lowercase letter and use a-z, 0-9 and _ (up to 32)',
  'palette.chip': '{name} {color} (click: primary, right-click: secondary)',

  'tool.pen': 'Pen (B)',
  'tool.eraser': 'Eraser (E)',
  'tool.fill': 'Fill (F)',
  'tool.gradient': 'Gradient: drag across an area of one color, from the primary to the secondary color (right button: reversed). Shift: 45° steps',
  'tool.picker': 'Eyedropper (K). Hold Alt while painting to pick too',
  'tool.line': 'Line (U). Shift: 45° steps',
  'tool.rect': 'Rectangle (U). Shift: square',
  'tool.fillShapes': 'Filled rectangles',
  'tool.brushSize': 'Brush size',
  'tool.group': 'Paint tools',

  'uv.auto': 'Auto UV',
  'uv.autoSelected': 'Lay out the UVs of the selected cubes again',
  'uv.autoAll': 'Lay out the UVs of all cubes again',
  'uv.face': 'Face',
  'uv.faceAll': 'All',
  'uv.texture': 'Texture',
  'uv.textureNone': '(none)',
  'uv.rotation': 'Rotation',
  'uv.mixed': '(mixed)',
  'uv.selectHint': 'Select cubes to edit their UVs',
  'uv.boxHint': 'Drag to move the UV layout (whole pixels)',
  'uv.faceHint': 'Drag to move, drag a corner to resize (Shift: 0.25 steps)',
  'uv.notBoxTexture': 'Entity models only use their first texture',
  'uv.noCubes': 'This model has no cubes yet',
  'uv.lockFailed': 'Could not get the lock, so the UV change was undone.',

  'label.pen': 'Draw on {tex}',
  'label.eraser': 'Erase on {tex}',
  'label.fill': 'Fill on {tex}',
  'label.gradient': 'Gradient on {tex}',
  'label.line': 'Line on {tex}',
  'label.rect': 'Rectangle on {tex}',
  'label.createTexture': 'Create texture {name}',
  'label.resizeTexture': 'Resize {tex} to {w}×{h}',
  'label.paletteAdd': 'Add {name} to the palette of {tex}',
  'label.moveUV': 'Move UV of {target}',
  'label.resizeUV': 'Resize UV of {target}',
  'label.autoUV': 'Auto UV for {target}',
  'label.faceTexture': 'Set texture of {target} to {tex}',
  'label.faceTextureNone': 'Remove texture of {target}',
  'label.faceRotation': 'Rotate UV of {target} to {deg}°',
  'label.cubes': '{n} cubes',
  'label.allCubes': 'all cubes',
};

const table: Record<StrKey, string> = lang === 'ja' ? ja : en;

/** Returns the string for key in the UI language, with {name} placeholders filled. */
export function tr(key: StrKey, vars?: Record<string, string | number>): string {
  let s: string = table[key] ?? en[key] ?? key;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return s;
}

/** For tests: both tables. */
export const _tables: { ja: Record<StrKey, string>; en: Record<StrKey, string> } = { ja, en };
