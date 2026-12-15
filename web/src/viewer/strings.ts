// The viewer's strings in Japanese and English. The language follows the
// host's locale (hostContext.locale), else the browser. The English table
// is typed with the Japanese table's keys, so a missing key is a compile
// error.

const ja = {
  'title': 'Tsumiki',
  'waiting': 'Claude がモデルを見るのを待っています…',
  'loading': '読み込み中…',
  'live': 'ライブ',
  'liveTitle': 'Claude の変更がここに映ります',
  'claudeEditing': 'Claude が編集中',
  'labelSep': '：',
  'humanEditing': '人が編集中',
  'unsaved': '未保存',
  'past': 'このときの画像',
  'pastTitle': 'Claude がこのとき見た画像です。動くビューは最新の表示にあります',
  'offline': '接続できません',
  'offlineTitle': 'Tsumiki に接続できません。少しずつ間をあけて試し直します',
  'paused': '一時停止中',
  'pausedTitle': 'しばらく変更がないので、変更を確かめるのを止めています',
  'resume': '再開',
  'resumeTitle': 'Claude の変更をまたここに映します',
  'noWebGL': 'このビューでは 3D を表示できません（WebGL が使えません）。Claude が見た画像を表示しています',
  'renderFailed': 'render が失敗しました',
  'cancelled': 'render は取り消されました',
  'reset': '視点を戻す',
  'resetTitle': 'Claude が見た角度に戻して、モデル全体を映します',
  'openEditor': 'エディタで開く',
  'openEditorTitle': 'ブラウザの Tsumiki エディタでこのモデルを開きます',
  'fullscreen': '広げる',
  'fullscreenTitle': '会話の横（できないときは全画面）に大きく出します',
  'exitFullscreen': '会話に戻す',
  'exitFullscreenTitle': '会話の中の表示に戻します',
  'hint': 'ドラッグで回す・右ドラッグで動かす・Ctrl（⌘）+ホイールで拡大',
  'hintFullscreen': 'ドラッグで回す・右ドラッグで動かす・ホイールで拡大',
  'imageAlt': 'Claude が render で見たモデルの画像',
  'canvasLabel': 'モデルの 3D ビュー',
};

type Key = keyof typeof ja;

const en: Record<Key, string> = {
  'title': 'Tsumiki',
  'waiting': 'Waiting for Claude to look at the model…',
  'loading': 'Loading…',
  'live': 'Live',
  'liveTitle': "Claude's changes show up here",
  'claudeEditing': 'Claude is editing',
  'labelSep': ': ',
  'humanEditing': 'Someone is editing',
  'unsaved': 'Unsaved',
  'past': 'Image of this moment',
  'pastTitle': 'What Claude saw at this moment. The live view is the newest one',
  'offline': 'Cannot connect',
  'offlineTitle': 'Tsumiki cannot be reached. Trying again, a little less often each time',
  'paused': 'Paused',
  'pausedTitle': 'Nothing changed for a while, so the view stopped checking for changes',
  'resume': 'Resume',
  'resumeTitle': "Show Claude's changes here again",
  'noWebGL': 'This view cannot show 3D (no WebGL). Showing the image Claude saw',
  'renderFailed': 'The render failed',
  'cancelled': 'The render was cancelled',
  'reset': 'Reset view',
  'resetTitle': 'Back to the angle Claude looked from, showing the whole model',
  'openEditor': 'Open in editor',
  'openEditorTitle': 'Open this model in the Tsumiki editor in the browser',
  'fullscreen': 'Expand',
  'fullscreenTitle': 'Show it larger, next to the conversation (or full screen)',
  'exitFullscreen': 'Back to chat',
  'exitFullscreenTitle': 'Show it in the conversation again',
  'hint': 'Drag to turn · right-drag to move · Ctrl (⌘) + wheel to zoom',
  'hintFullscreen': 'Drag to turn · right-drag to move · wheel to zoom',
  'imageAlt': 'The image of the model that Claude looked at with render',
  'canvasLabel': '3D view of the model',
};

export type StringKey = Key;

/** The strings of a locale ("ja..." = Japanese, otherwise English). */
export function strings(locale: string | undefined): (key: Key) => string {
  const table: Record<Key, string> = (locale ?? '').toLowerCase().startsWith('ja') ? ja : en;
  return (key) => table[key];
}

export const KEYS = Object.keys(ja) as Key[];
export const TABLES = { ja, en } as const;
