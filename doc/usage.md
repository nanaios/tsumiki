# Tsumiki 説明書

最終更新：2026-12-05

> v0.1.0 はプレリリースです。書き出した JSON モデルをゲームで読み込めるかと、マーケットプレイスからのプラグインの導入は、まだ確かめていません。進み具合は [progress.md](progress.md) にあります。

Tsumiki の入れ方と使い方です。仕組みや設計の理由は [spec.md](spec.md) と [decisions.md](decisions.md) にあります。

## 必要なもの

- Windows、macOS、Linux のどれか
- Claude Code（デスクトップアプリ、CLI、IDE 拡張のどれでも）。MCP に対応したほかのクライアントからも使えます
- Minecraft Java 版 1.21 系の Mod のプロジェクト（NeoForge か Fabric）

## インストール

### 配布されているバイナリを使う

1. [GitHub Releases](https://github.com/nanaios/tsumiki/releases) から、自分の OS 用のファイルを落として展開します。
2. 中の `tsumiki`（Windows では `tsumiki.exe`）を、PATH の通ったフォルダに置きます。
3. `tsumiki version` で版が表示されれば完了です。

macOS では署名していないため、最初の起動が止められることがあります。そのときは `xattr -d com.apple.quarantine <置いた場所>/tsumiki` を実行してください。

### ソースからビルドする

Go 1.26 以降と Node.js 22 以降が必要です。

- macOS と Linux：`make`（`bin/tsumiki` ができます）
- Windows：`powershell -ExecutionPolicy Bypass -File scripts\build.ps1`（`bin\tsumiki.exe` ができます）

## ワークスペースを用意する

Mod のフォルダ（`build.gradle` があるフォルダ）で次を実行します。

```
tsumiki init
```

- `.tsumiki/` フォルダができます。ここがワークスペースの印です。
- modid とパッケージは `neoforge.mods.toml`、`fabric.mod.json`、`gradle.properties` から読み取って `.tsumiki/workspace.json` に書きます。読み取れなかったときは `--modid` と `--package` で指定します。
- ポートとトークンは、ホームフォルダの `~/.tsumiki/` に本人だけが読める形で保存します。リポジトリには入りません。

`.tsumiki/` は Git に入れてください。パーツの短い ID（`c12` など）の対応表が入っていて、別の PC でも同じ ID になります。ログ（`.tsumiki/logs/`）は `.tsumiki/.gitignore` で除外されます。

### workspace.json の項目

| 項目 | 既定値 | 意味 |
| --- | --- | --- |
| `modid` | 自動で読み取り | アセットの名前空間 |
| `package` | 自動で読み取り | Java のパッケージ（Java の書き出しで使う予定） |
| `models_dir` | `models` | `.bbmodel` を置くフォルダ。モデル ID はここからの相対パスです |
| `assets_dir` | `src/main/resources/assets` | テクスチャと JSON モデルの書き出し先 |
| `lock.claude_seconds` | 60 | Claude のロックの期限（秒） |
| `lock.human_seconds` | 60 | 人間のロックの期限（秒） |
| `unload_minutes` | 10 | 誰も見ていないモデルを保存してメモリから外すまでの時間（分） |
| `idle_shutdown_minutes` | 60 | 誰も使っていないとき、常駐プロセスが終了するまでの時間（分）。-1 で終了しない |

## Claude Code につなぐ

どちらかの方法でつなぎます。

### プラグインで入れる（おすすめ）

Claude Code の中で次の2行を実行します。

```
/plugin marketplace add nanaios/tsumiki
/plugin install tsumiki@tsumiki
```

MCP の設定と、ツールの使い方のスキルが入ります。どのプロジェクトでも使えるので、プロジェクトごとの設定は要りません。

### プロジェクトの .mcp.json に書く

Mod のフォルダの `.mcp.json` に次を書きます。`tsumiki init --mcp-json` でも書き込めます。

```json
{ "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }
```

ポートもトークンも入らないので、Git に入れて問題ありません。初回は Claude Code が使ってよいかを確認します。

### ツールを使うたびの確認を省く

Claude Code は、Tsumiki のツールを呼ぶたびに使ってよいかを確認することがあります。省くときは、`.claude/settings.json` の `permissions.allow` で Tsumiki のツールを許可します。名前は入れ方で変わります。

- プラグインで入れた場合：`mcp__plugin_tsumiki_tsumiki`
- `.mcp.json` に書いた場合：`mcp__tsumiki`

```json
{ "permissions": { "allow": ["mcp__plugin_tsumiki_tsumiki"] } }
```

### つながる仕組み

Claude Code のセッションが始まると、`tsumiki mcp` が起動します。これはワークスペースを探し、常駐プロセス（`tsumiki serve`）が動いていなければ裏で起動して、メッセージを受け渡します。常駐プロセスはワークスペースごとに1つで、複数のセッションから同じプロセスを使います。

## エディタ画面を開く

- Claude に「エディタの URL を教えて」と頼むか、`tsumiki open` を実行すると URL が分かります。
- Claude デスクトップアプリの内蔵ブラウザで開くと、チャットの横で見られます。ふつうのブラウザでも開けます。
- `http://127.0.0.1:<ポート>/` がモデル一覧で、新しいモデルもここで作れます。`/?model=entity/wolf` が各モデルのページです。
- 1ページに1モデルです。別のモデルは別のタブやウィンドウで開きます。

## 使い方の流れ

1. Claude に頼みます。例：「狼のエンティティモデルを作って。頭、胴、脚4本、しっぽ」
2. Claude がモデルを作り、パーツを足していきます。変更はすぐ画面に出て、Claude が触ったパーツはしばらく色付きで強調されます。
3. 手直しします。パーツを選んで動かしたり、数値を直したりします。「これをもう少し太くして」のように、選んだパーツを指して頼むこともできます。
4. テクスチャを描きます。Claude に塗ってもらうことも、描画モードで自分で描くこともできます。
5. 保存します（Ctrl+S、または Claude に頼む）。`models/entity/wolf.bbmodel` と、テクスチャの PNG（`assets/<modid>/textures/...`）が書き出されます。
6. ブロックとアイテムは、メニューの「JSON を書き出す」で `assets/<modid>/models/...` に JSON モデルを書き出します。エンティティの Java コードの書き出しはまだありません。`.bbmodel` を Blockbench で開いて書き出してください。

`.bbmodel` は Blockbench の形式なので、Blockbench で開いて続きを編集することもできます。

## 編集権（ロック）

モデルごとにロックが1つあり、編集できるのはロックを持っている側だけです。見ること、選ぶこと、カメラを動かすこと、保存と書き出しは、いつでも誰でもできます。

- 画面の上の帯と下のステータスバーに、いまの持ち主が出ます。
- Claude が持っている間は、編集の道具がグレーになります。「強制解除…」を押すと、確認のあとで編集権を取れます。Claude のそれまでの変更は残ります。
- 人間は、最初に編集した時点でロックを取ります。60秒操作しないか、「Claude に渡す」を押すと手放します。
- Claude が編集を希望すると、「Claude が編集を希望しています」と通知が出ます。
- 元に戻す（Ctrl+Z）は、Claude の編集1回分が1回です。ロックを持っていれば、Claude の変更も取り消せます。

## 画面の操作

左がアウトライナー、中央が 3D ビュー、右上がプロパティ、右下が UV とテクスチャです。モードは「編集」と「描画」の2つです。

- 上のバーの右端のボタンで、アウトライナーと右のパネルを別々に隠せます。Ctrl+B は両方をまとめて切り替えます。
- パネルの幅と、プロパティと UV パネルの境目は、ドラッグで変えられます。右のパネルの幅と境目は、編集と描画で別々に覚えます（描画では UV パネルが大きくなります）。
- 窓が狭いとき（Claude デスクトップアプリの内蔵ブラウザなど）は、3D ビューが狭くなりすぎないようにパネルを縮めます。上のバーのボタンは文字を隠し、入らなければ2行になります。
- モデル ID の横の点は、保存していない変更があることを示します。
- 描画モードの「グラデーション」（塗りつぶしの隣のボタン。キーはありません）は、起点と同じ色でつながった範囲を、ドラッグした向きに、メインの色からサブの色へなめらかに塗ります。起点のピクセルがメインの色、終点のピクセルがサブの色ちょうどになり、その手前と先は同じ色のままです。右ボタンでドラッグすると逆になり、Shift を押すと 45° 刻みになります。離すと確定し（1回の取り消しの単位）、Esc でやめます。動かさずに離すと何もしません。Claude にも「この面を水色から紫へのグラデーションで塗って」のように頼めます。
- Claude の編集中は、Claude が変えた場所へ 3D ビューのカメラが動きます。変えた場所がもう画面に収まっていれば動きません。Claude が画像（`render`）でモデルを確かめたときは、Claude が見たのと同じ角度へカメラが回り、モデル全体を映します（4方向をまとめた `sheet` では、左上の iso の角度）。自分でカメラを動かすと止まり、ロックの帯の「追従を再開」で戻ります（Claude のロックが終わったときも戻ります）。止めたいときは、ロックの帯のカメラのボタン（「カメラで追う」）でオフにします。この設定はブラウザに残ります。

### マウス（3D ビュー）

| 操作 | マウス |
| --- | --- |
| 回転 | 左ドラッグ |
| 平行移動 | 右ドラッグ |
| ズーム | ホイール、Shift+左ドラッグ |
| 選択 | クリック（Ctrl で追加・解除、Shift で追加） |

### ショートカット

Blockbench の既定の割り当てに合わせています。macOS では Ctrl を Cmd に、Delete を Backspace に読み替えます。

| 操作 | キー |
| --- | --- |
| 移動 / リサイズ / 回転 / 原点（ピボット） | V / S / R / P |
| 直前の道具と入れ替え | Space |
| ペン / 消しゴム / 図形（直線と矩形を切り替え） | B / E / U |
| 塗りつぶし / スポイト（Tsumiki 独自） | F / K（描画中に Alt を押すと一時的にスポイト） |
| 元に戻す / やり直す | Ctrl+Z / Ctrl+Y（Ctrl+Shift+Z も可） |
| コピー / 切り取り / 貼り付け | Ctrl+C / Ctrl+X / Ctrl+V |
| 複製 / 削除 / 名前の変更 | Ctrl+D / Delete / F2 |
| すべて選択 / 選択の反転 | Ctrl+A / Ctrl+I |
| 保存 / グループの追加 | Ctrl+S / Ctrl+G |
| 選択したもの以外を隠す（表示だけ） | I |
| サイドバーの表示切替 | Ctrl+B |
| カメラ：初期 / 下 / 南 / 北 / 東 / 上 / 西 | テンキー 1 / 2 / 4 / 6 / 7 / 8 / 9 |
| 透視投影と平行投影の切替 | テンキー 5 |
| 表示モード（テクスチャ / 単色 / ワイヤーフレーム） | Z |
| ピクセルグリッドの表示切替 | G |

キューブの追加とモードの切り替えは、Blockbench と同じくキーがなく、ボタンで行います。

## ファイルの置き場所

| もの | 場所 |
| --- | --- |
| モデル | `<models_dir>/<モデル ID>.bbmodel`（例：`models/entity/wolf.bbmodel`） |
| テクスチャ | `<assets_dir>/<modid>/textures/<種類>/<名前>.png` |
| JSON モデル（ブロック・アイテム） | `<assets_dir>/<modid>/models/<block か item>/<名前>.json` |
| ブロックステート、アイテム定義 | 書き出し時に、まだなければ作ります（すでにあれば触りません） |
| 短い ID の対応表 | `.tsumiki/models/<モデル ID>.json` |
| 常駐プロセスのログ | `.tsumiki/logs/daemon.log` |
| ポートとトークン | `~/.tsumiki/workspaces.json` |

## コマンド

| コマンド | 内容 |
| --- | --- |
| `tsumiki init [フォルダ]` | ワークスペースを作る。`--modid`、`--package`、`--models-dir`、`--assets-dir`、`--mcp-json` |
| `tsumiki mcp` | Claude Code から起動される MCP サーバー（中継役）。手で実行することはありません |
| `tsumiki serve` | 常駐プロセスを前面で動かす（ふつうは `tsumiki mcp` が裏で起動します） |
| `tsumiki open [モデル ID]` | 常駐プロセスを起動して、エディタの URL を表示する。`--browser` でブラウザを開く |
| `tsumiki status` | ワークスペースと常駐プロセスの状態を表示する |
| `tsumiki stop` | 常駐プロセスを止める（開いているモデルは保存されます） |
| `tsumiki version` | 版を表示する |

## 困ったとき

- **Claude が `NO_WORKSPACE` を返す**：`.tsumiki/` が見つかっていません。Mod のフォルダで `tsumiki init` を実行してください。Claude に頼んでもかまいません。
- **画面が「接続が切れました」のままになる**：常駐プロセスが止まっています。Claude のツールを使うか、`tsumiki open` を実行すると起動します。
- **ポートがほかのプログラムに使われていた**：自動で別のポートに切り替わります。URL は `tsumiki open` で確かめてください。
- **ログを見たい**：`.tsumiki/logs/daemon.log` にあります。
- **常駐プロセスを止めたい**：`tsumiki stop` を実行します。誰も使っていなければ、60分で自動的に終了します。

## セキュリティ

- 常駐プロセスは `127.0.0.1` でだけ待ち受けます。LAN のほかの PC からは見えません。
- MCP の呼び出しにはトークンが必要です。トークンは `~/.tsumiki/` に本人だけが読める形で置いてあり、`.mcp.json` やリポジトリには入りません。
- エディタ画面と WebSocket は、`Host` と `Origin` を確かめて、ほかの Web サイトからの操作（DNS リバインディング）を防ぎます。エディタ画面にはトークンがないため、同じ PC のほかのプログラムからは接続できます。共有の PC では、使い終わったら `tsumiki stop` で止めてください。
- ファイルの読み書きは、ワークスペースのフォルダの中だけに限られます。

## 免責事項

Tsumiki は Minecraft の公式製品ではなく、Mojang や Microsoft とは関係がありません。Blockbench とも関係はありません。バニラのテクスチャなど、ゲームの素材は同梱していません。
