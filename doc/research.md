# 調査メモ

調査日：2026-12-03。設計を決めるために調べた内容と、その出典です。

## 1. Claude Code が stdio の MCP サーバーを起動するときの作業フォルダ

**結論：作業フォルダには頼らず、環境変数 `CLAUDE_PROJECT_DIR` でワークスペースを探す。**

- Claude Code の公式ドキュメントには、stdio の MCP サーバーをどの作業フォルダで起動するかが書かれていない。`.mcp.json` の `cwd` 項目についての記載もない。
- `.mcp.json` の `cwd` 指定が無視されるという不具合報告が、macOS 版（2.1.4）と Windows 版（2.1.123）の両方で出ている。どちらも解決済み扱いだが、どの版で直ったかは確認できなかった。
- 公式ドキュメントによると、Claude Code は起動した MCP サーバーの環境変数 `CLAUDE_PROJECT_DIR` に、プロジェクトのフォルダを入れて渡す。目的は「作業フォルダに頼らずにプロジェクト内のパスを解決できるようにするため」と説明されている。
- この変数は、Claude Code 自身ではなく起動したサーバーの環境に入る。そのため、プロジェクト用の `.mcp.json` の `command` や `args` に `${CLAUDE_PROJECT_DIR}` と書く場合は、`${CLAUDE_PROJECT_DIR:-.}` のように既定値が必要。プラグインに同梱した設定では、そのまま置き換えられる。
- `.mcp.json` では `${VAR}` と `${VAR:-default}` の形で環境変数を展開できる。
- この PC には Claude Code の CLI が入っていなかったため、実際に起動しての確認はしていない。

出典：

- [Claude Code ドキュメント：Connect Claude Code to tools via MCP](https://code.claude.com/docs/en/mcp.md)
- [Stdio MCP server cwd field silently ignored on Windows (2.1.123)](https://claudeissues.com/issue/54786-stdio-mcp-server-cwd-field-silently-ignored-on-windows-2-1-123)
- [[BUG] MCP config: cwd field in .mcp.json is completely ignored](https://claudeissues.com/issue/17565-bug-mcp-config-cwd-field-in-mcp-json-is-completely-ignored)

## 2. Blockbench の既定のショートカット

**結論：主な道具と編集操作のキーは分かった。保存やキューブ追加などは未確認。**

Blockbench には既定のキーをまとめた一覧のファイルがない。各操作（Action）が、定義と一緒に自分の既定キー（`keybind: new Keybind({...})`）を持っている。そのため、ソースコードのファイルを1つずつ読んで集めた（[GitHub の master ブランチ](https://github.com/JannisX11/blockbench)、2026-12-03 時点。コミットは特定していない）。

「原文」は取得したソースで直接確かめたもの、「要約経由」は長いファイルを要約を通して読んだもので、原文では確かめていない。

### 道具

| 操作 | キー | 確認 | 出典 |
| --- | --- | --- | --- |
| 移動 | V | 原文 | [main_tools.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/interface/main_tools.ts) |
| リサイズ | S | 原文 | 同上 |
| 回転 | R | 原文 | 同上 |
| 原点（ピボット） | P | 原文 | 同上 |
| 頂点スナップ | X | 原文 | 同上 |
| 引き伸ばし | Alt+S | 原文 | 同上 |
| 道具を一時的に切り替え | Space（押している間は Alt） | 原文 | 同上 |
| サイドバーの表示切替 | Ctrl+B | 原文 | 同上 |
| 全画面（デスクトップ版のみ） | F11 | 原文 | 同上 |

### 描画

| 操作 | キー | 確認 | 出典 |
| --- | --- | --- | --- |
| ペン | B | 要約経由 | [painter.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/texturing/painter.js) |
| 消しゴム | E | 要約経由 | 同上 |
| 図形 | U | 要約経由 | 同上 |
| 範囲選択 | M（Shift で追加、Ctrl で除外） | 要約経由 | 同上 |
| レイヤーの移動 | Shift+V | 要約経由 | 同上 |
| 描画用グリッドの表示切替 | G | 要約経由 | 同上 |
| グラデーション | なし（定義がコメントアウトされている） | 要約経由 | 同上 |
| 塗りつぶし | なし | 要約経由 | 同上 |
| スポイト | なし | 要約経由 | 同上 |

### 編集

| 操作 | キー | 確認 | 出典 |
| --- | --- | --- | --- |
| 元に戻す | Ctrl+Z | 原文 | [undo.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/undo.js) |
| やり直す | Ctrl+Y | 原文 | 同上 |
| コピー | Ctrl+C（Shift で複数） | 原文 | [copy_paste.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/copy_paste.js) |
| 切り取り | Ctrl+X | 原文 | 同上 |
| 貼り付け | Ctrl+V | 原文 | 同上 |
| 複製 | Ctrl+D | 原文 | [shared_actions.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/interface/shared_actions.ts) |
| 削除 | Delete（Alt+Delete で頂点を残す） | 原文 | 同上 |
| 名前の変更 | F2 | 原文 | 同上 |
| すべて選択 | Ctrl+A | 原文 | 同上 |
| 選択の反転 | Ctrl+I | 原文 | 同上 |

### 表示

| 操作 | キー | 確認 | 出典 |
| --- | --- | --- | --- |
| カメラ：初期 | テンキー 1 | 要約経由 | [preview.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/preview/preview.ts) |
| カメラ：下 | テンキー 2 | 要約経由 | 同上 |
| カメラ：南 | テンキー 4 | 要約経由 | 同上 |
| 透視投影と平行投影の切替 | テンキー 5 | 要約経由 | 同上 |
| カメラ：北 | テンキー 6 | 要約経由 | 同上 |
| カメラ：東 | テンキー 7 | 要約経由 | 同上 |
| カメラ：上 | テンキー 8 | 要約経由 | 同上 |
| カメラ：西 | テンキー 9 | 要約経由 | 同上 |
| 表示モードの選択（ワイヤーフレームなど） | Z | 要約経由 | 同上 |
| ピクセルグリッドの表示切替 | G | 要約経由 | 同上 |
| 市松模様の背景の表示切替 | T | 要約経由 | 同上 |
| 選択部分にカメラを合わせる | 既定キーなし（Shift で回転のみ、Ctrl でズーム） | 要約経由 | 同上 |

カメラの向きの名前は、Blockbench では front / back ではなく south / north / east / west。テンキーのキー番号（96〜105 がテンキーの 0〜9）は、[keyboard.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/interface/keyboard.js) の `getCode` を原文で確かめた。

### その他の分かったこと

- macOS では Ctrl が Cmd に、Delete が Backspace に置き換わる（keyboard.js、原文）。
- 3D ビューのマウス操作（既定）：選択と回転が左ボタン、平行移動が右ボタン、ズームが Shift+左ボタン（main_tools.ts、原文。ソースにはボタン番号 1 / 3 で書かれており、左・右への読み替えは推測）。
- マウス向けの割り当てプリセット（keymap `mouse`）では、回転が中ボタン、平行移動が Shift+中ボタン、ズームが Ctrl+中ボタン、範囲選択が左ボタン、副色での描画が右ボタンになる（keyboard.js、原文。ボタン番号 1 / 2 / 3 を左・中・右と読み替えたのは推測）。
- Blender、Cinema 4D、Maya 風のキー割り当てのプリセットがある（`keymaps/*.bbkeymap`、中身は未確認）。

### 見つからなかったもの

保存、キューブの追加、グループの追加、表示/非表示の切替、編集・描画・アニメーションのモード切替。[modes.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/modes.ts) と [file_system.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/file_system.ts) には定義がなかった。`js/outliner/`、`js/modeling/`、`js/interface/menu_bar.ts` などの、まだ読んでいないファイルにあると思われる。

### 参考

- [Blockbench Overview & Tips](https://www.blockbench.net/wiki/guides/blockbench-overview-tips)：キー割り当てを作業効率化の手段として紹介しているが、既定キーの一覧はない。
- [Blockbench Wiki](https://www.blockbench.net/wiki/)：キー割り当てのページはなかった。
