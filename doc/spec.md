# Tsumiki 仕様書

最終更新：2026-12-06（実装中。進み具合は [progress.md](progress.md)、実装で決め直したことは [decisions.md](decisions.md) の「実装での決定」にあります）

## 概要

Claude が MCP 経由でモデルを作り、直し、テクスチャを塗ります。人間はその様子をチャットの横（Claude デスクトップアプリの内蔵ブラウザ）でリアルタイムに見て、同じ画面で手直しもできます。そういう Minecraft Java 版向けのモデルエディタで、名前は Tsumiki（積み木）です。操作感は Blockbench に寄せますが、コードは流用しません。

- 対象：Minecraft 1.21 系、NeoForge と Fabric
- 扱うモデル：エンティティ、ブロック、アイテム。複数のモデルを同時に開ける（1ページに1モデル）
- 配布：オープンソースとして公開する

## 決定事項

ここまでの検討で、次の方針が決まっています。

| 項目 | 決定 |
| --- | --- |
| 構成 | Go の常駐プロセス（MCP、エディタ画面、WebSocket）。ワークスペース1つにつきプロセス1つ |
| 起動 | MCP の stdio 中継（tsumiki mcp）が、セッション開始時にワークスペースのプロセスを起動する。フックは使わない。ポートはワークスペースごとに割り当てる |
| 単位 | ワークスペース（Mod のソースフォルダ1つ）と、モデル（`.bbmodel` 1つとそのテクスチャ）の2段階 |
| 複数モデル | 同時に開ける。1ページに1モデルで、URL は `?model=...`。タブは作らない。開けるモデル数の上限はなし。10分間誰も見ていないモデルは保存してメモリから外す |
| MCP | 粒度の粗いツール6個。詳しい説明は `help` で必要なときに取得。結果は要約と差分で返す |
| 操作感 | Blockbench に寄せる。コードは流用しない（GPL-3.0 の義務を避ける）。名前は Tsumiki（コマンドは tsumiki、設定フォルダは .tsumiki/） |
| テクスチャを描く機能 | 必須。2D の UV エディタと 3D モデルの表面の両方で描ける。テクスチャのサイズ上限はなし |
| アニメーション | 後回し。データ構造に追加の余地だけ残す |
| 編集権限 | モデルごとに1つのロック。期限は Claude 60秒、人間 60秒（設定で変更可） |
| 対象 | Minecraft 1.21 系、NeoForge と Fabric、名前は Mojang の公式名 |
| モデルの種類 | エンティティ、ブロック、アイテム |
| UV | Box UV と面ごとの UV の両方 |
| 保存 | `.bbmodel` 互換。テクスチャは PNG を別ファイルで置き、ワークスペースの `assets` に直接書き出す |
| 画面 | Svelte と three.js（WebGL2）。wasm は使わない |
| 閲覧できる範囲 | 同じ PC のみ。LAN への公開はしない |
| 公開 | する。ライセンスは MIT |

## システム構成

Go の常駐プロセス1つが、MCP サーバー、エディタ画面の配信、WebSocket、モデル本体をすべて受け持ちます。1つのプロセスが複数のモデルを同時に開き、ロック、操作ログ、画面への配信先をモデルごとに分けて持ちます。

![システム構成：編集はすべて Go の1か所を通り、Claude と画面に同じ状態が届く](images/architecture.png)

Claude（`/mcp`）も人間（WebSocket の `/ws`）も、編集は必ず「操作の受付」を通ります。ここでロックを確認してから適用し、結果を WebSocket で画面に配信します。エディタの画面ファイルは `/` で配り、Go のバイナリに埋め込みます。

- **MCP の接続**：Claude Code からは stdio の MCP サーバー `tsumiki mcp` として起動してもらいます。これは常駐プロセスへの中継役で、stdio と Streamable HTTP（`/mcp`）の間でメッセージを受け渡すだけです。モデルやロックは常駐プロセスが持つので、セッションごとに状態が分かれることはありません。
- **起動**：中継役は、Claude Code が環境変数 CLAUDE\_PROJECT\_DIR で渡すプロジェクトのフォルダから上へたどって `.tsumiki/` のあるフォルダをワークスペースとして見つけます。その常駐プロセスが動いていなければ、切り離して起動します。Claude Code はセッション開始時に MCP サーバーにつなぐので、フックなしでも同じタイミングで立ち上がります。
- **設定ファイル**：`.mcp.json` は `{"command": "tsumiki", "args": ["mcp"]}` だけです。ポートもトークンも含まないので、Git に入れても、Claude Code プラグインに同梱しても問題ありません。他の MCP クライアントも同じ設定で使えます。
- **ポートとトークン**：ワークスペースを初期化するときに、47300 番から空いているポートを割り当て、トークンを生成します。どちらもユーザーのホームフォルダの `~/.tsumiki/` に、本人だけが読める形で保存します。
- **テクスチャのストローク**：手応えのために画面側ですぐ描き、同じ内容を操作として Go に送ります。

## 編集権限（ロック）

ロックはモデルごとに1つです。編集できるのは、ロックを持っている側だけです。見ること、選ぶこと、カメラを動かすこと、`query` と `render` は、どの状態でも誰でもできます。

![ロックの状態遷移：ロックは常に1人だけが持ち、人間だけが強制的に取り上げられる](images/lock-states.png)

Claude から人間のロックを奪う手段はありません。代わりに `lock_request` を送ると、エディタに「Claude が編集を希望しています」と通知が出ます。

- **Claude 側**：`edit` を呼ぶと、空いていれば自動でロックを取ります。複数の手順をまとめて行うときは `lock_acquire` で明示的に取ります。期限は60秒で、呼ぶたびに延びます。作業が終わったら `lock_release` で手放します。同じモデルを別の Claude セッションが編集中なら、LOCKED\_BY\_OTHER\_CLAUDE を返します。
- **人間側**：最初に編集した時点でロックを取ります。60秒操作しないか、「Claude に渡す」ボタンを押すと手放します。期限は設定で変えられます。
- **強制解除**：確認ダイアログを挟みます。Claude の `edit` は1回ごとに丸ごと適用されるので、途中で奪ってもデータは壊れません。奪われたあと、Claude の次の呼び出しには `LOCK_LOST` と、その間の変更の要約を返します。
- **画面の表示**：Claude が持っている間は「Claude が編集中：頭部のテクスチャを塗っています」のような帯を出し、編集用の道具をグレーアウトします。
- **undo**：Claude の `edit` 1回が undo 1回分です。ロックを持っていれば、人間は Claude の操作も取り消せます。

## MCP ツール仕様

ツールは6個に絞ります。ツールの説明は短く保ち、細かい仕様は `help` で必要なときだけ読ませて、コンテキストの消費を抑えます。

| ツール | 役割 | 主な引数 | 返すもの |
| --- | --- | --- | --- |
| `model` | モデルの一覧、新規作成、対象の選択、保存、書き出し、状態の確認、ロック | `action`（list / new / select / save / export / info / lock\_acquire / lock\_release / lock\_request）、`model`、`kind`、`format` | 要約（パーツ数、テクスチャ一覧、ロック状態、人間の選択中パーツ）。書き出しは書いたファイルのパス |
| `query` | モデルを読む | `what`（outline / element / selection / textures / uv\_layout）、`ids`、`fields`、`depth`、`page` | 既定は階層と ID の要約。指定したパーツの指定した項目だけを詳しく返す |
| `edit` | 形を変える | `ops`（操作の配列）、`label` | 変更したパーツの変更後の値だけ（差分） |
| `texture` | テクスチャを描く、読む | `texture`、`ops` | 変更した範囲と件数。読み取りはパレット番号の小さな格子 |
| `render` | 見た目を画像で確かめる | `view`（front / back / left / right / top / iso、4方向を1枚にまとめる sheet、または yaw と pitch）、`size`（最大 768。既定は 512、sheet は 768）、`highlight`、`show`（model / texture / uv） | PNG 画像1枚 |
| `help` | 詳しい仕様を読む | `topic`（例：`workflow`、`quality`、`edit.ops`、`texture.ops`、`export.java`、`coords`） | その項目の説明だけ |

`help` の `workflow` と `quality` には、質を上げる作り方を書きます。1つの段階の操作はまとめて渡し、段階ごとに `render`（`view: "sheet"`）で見て直す、という進め方です。2026-12-06 に Blockbench 向けの MCP と比べて、見直さずに一度で作ると出来が落ちるとわかったためです（[mcp-comparison.md](mcp-comparison.md)）。

### 対象モデルの選び方

- ワークスペースは Go の起動時に決まります。Claude が選ぶのはその中のモデルです。
- `model` ツールの `select` で対象を選ぶと、サーバーが MCP の接続ごとに覚えます。接続は、中継役が付ける接続キー（`Tsumiki-Connection` ヘッダー）で区別し、キーがなければ `Mcp-Session-Id` で区別します。MCP の 2026-07-28 版にはセッションがないためです。以降の `query`、`edit`、`texture`、`render` は指定なしでそのモデルに効きます。
- 別のモデルを一時的に触るときだけ、各ツールに `model` 引数を付けます。
- 取り違えを防ぐため、返答の先頭に `[entity/wolf]` のように対象のモデル ID を付けます。
- 接続ごとに対象を覚えるので、Claude Code のセッションを2つ立ち上げて、別々のモデルを並行して作れます。

### コンテキストを節約するための決まり

- `.bbmodel` 全体や PNG の base64 は返さない。
- パーツは短い固定 ID（`g3` はグループ、`c12` はキューブ、`t1` はテクスチャ）で指す。
- 一覧はページ分けし、1回の返答に上限を設ける。
- `query` の outline は1パーツ1行の文字列で返す。

```
g1 head  pivot(0,24,0)
  c1 skull   8x8x8  at(-4,24,-4)  uv(0,0)
  c2 snout   4x3x2  at(-2,25,-6)  uv(24,0)
g2 body  pivot(0,24,0)
  c3 torso   8x12x4 at(-4,12,-2)  uv(16,16)
```

### edit の操作

- 追加・削除：`add_group`、`add_cube`、`delete`、`duplicate`
- 変更：`set`（`from` / `size` / `origin` / `rotation` / `inflate` / `mirror` / `uv_offset` / `visible` / `name`）
- 構造：`reparent`、`mirror_copy`（左右反転して複製）
- UV：`auto_uv`（Box UV を重ならないように自動で配置）

- そのほか：`set` の `move`（相対移動）と `faces`（面ごとの UV など）、モデル全体の `set_model`（名前、UV の広さ）
- ブロックとアイテムのキューブだけ：`add_cube` と `set` の `shade`（false で陰影なし）と `light_emission`（0〜15、面を明るく描く光の強さ）。Minecraft の JSON の要素の項目で、光る部品に使います。
- 同じ呼び出しの中で作ったパーツは、`"as": "$名前"` で名前を付けて、後の操作から指せます。

1回の `edit` に含まれる操作は丸ごと適用されます。1つでも失敗したら何も変わりません。1回の `edit` が undo 1回分になります。

### texture の操作

- 面単位の指示：`paint_face`（キューブと面を指定し、基本色、陰影の付け方、ノイズの強さ、縁取りを指定）
- ピクセル操作：`pixels`、`rect`、`line`、`flood_fill`
- グラデーション：`paint_face` と `rect` の `color` に色の並び（2〜16色）を渡すと、`angle`（CSS と同じ数え方。既定は 180° で1色目が上）の向きに、なめらかに変わる色で塗る（[gradient-study.md](gradient-study.md)）
- 管理：`create`（幅と高さ）、`resize`、`palette`（名前付きの色を登録）
- 読み取り：`read_region`（狭い範囲をパレット番号の格子で返す）

### エラー

| コード | 意味 | Claude の次の行動 |
| --- | --- | --- |
| `NO_MODEL_SELECTED` | 対象のモデルが選ばれていない | `model` の `list` と `select` で選ぶ |
| `LOCKED_BY_HUMAN` | 人間が編集中 | ユーザーに声をかけるか、`lock_request` を送る |
| `LOCKED_BY_OTHER_CLAUDE` | 別の Claude セッションが編集中 | ユーザーに伝えて待つ。奪わない |
| `LOCK_LOST` | 強制解除された。返答に、解除後の変更の要約を含める | 要約を読んでから作業を続ける |
| `NOT_FOUND` | 存在しない ID | `query` で ID を確かめ直す |
| `INVALID_OP` | 不正な操作。何番目の操作か、理由を含める | 直して送り直す |
| `OUT_OF_WORKSPACE` | ワークスペースの外への読み書き | 書き出し先を直す |

## データモデル

データは「ワークスペース → モデル → グループ → キューブ」の木構造と、テクスチャの一覧でできています。座標の単位はピクセル（1ブロック = 16）で、Y 軸が上向きです。Java のエンティティコードは Y 軸の向きと原点が違うので、その変換は書き出しのときに行います。

| 要素 | ID の形 | 主な項目 | Java 側の対応 |
| --- | --- | --- | --- |
| ワークスペース | — | Mod のソースフォルダ、modid、パッケージ、書き出し先、ポート、モデルの一覧 | Mod のプロジェクト1つ |
| モデル | `entity/wolf` | 名前、種類（entity / block / item）、テクスチャサイズ、UV の方式（box / per\_face）、`animations`（空の配列で予約） | `LayerDefinition` 1つ、またはモデル JSON 1つ |
| グループ | `g1`, `g2` … | 名前、`origin`（回転の中心）、`rotation`、子要素、表示/非表示 | `ModelPart` と `PartPose` |
| キューブ | `c1`, `c2` … | 名前、`from`、`size`、`inflate`、`rotation`、`origin`、UV | `addBox(...)`、または JSON の `elements` |
| テクスチャ | `t1`, `t2` … | 名前、ファイルのパス、幅、高さ、パレット | `assets/<modid>/textures/...` の PNG |

### UV

- **Box UV**（エンティティ）：キューブごとに `uv_offset`（`texOffs`）と `mirror` だけを持ちます。6面の配置はサイズから自動で決まります。
- **面ごとの UV**（ブロック、アイテム）：north / south / east / west / up / down の各面が、`uv`（4つの値）、テクスチャ、回転、`cullface`、`tintindex` を持ちます。

### 種類ごとの制約

ブロックとアイテムの JSON モデルでは、キューブの回転は1軸だけで、角度は -45 から 45 まで 22.5 度刻みです。グループは回転できず、`inflate` は使えず、座標は -16 から 32 の範囲に収めます。これに反する値は `edit` が `INVALID_OP` で拒否します。

エンティティでは、キューブ自体は回転できません（Java の `ModelPart` と同じ）。回転はグループで行います。テクスチャは1枚です。

### ID

- モデル ID は、ワークスペースのモデル用フォルダ（`models_dir`、既定は `models`）からの `.bbmodel` のパスを拡張子なしで書いたものです（`entity/wolf` は `models/entity/wolf.bbmodel`）。プロセスはワークスペースごとに1つなので、これで重なりません。ID をどこかに保存する必要もありません。
- ファイル名を変えると URL も変わります。古い URL を開いたときは「見つかりません」と表示し、一覧ページへのリンクを出します。
- グループ、キューブ、テクスチャの短い ID は、モデルの中での連番です。一度使った番号は、削除しても再利用しません。
- 短い ID は `.bbmodel` が持つ UUID との対応表で管理します。対応表は `.bbmodel` には入れず、ワークスペースの設定フォルダにモデルごとの別ファイルとして置きます。Blockbench で開いて保存し直しても消えないようにするためです。
- モデルを開いたとき、対応表にない UUID（Blockbench で足したパーツなど）には次の番号を振ります。消えたパーツの番号は欠番にします。

### 将来のアニメーションへの備え

グループをそのままボーンとして使える形にしておきます。`animations` は空の配列で予約し、キーフレームは後から追加します。

## エディタ画面

画面の並びは Blockbench に合わせます。左にアウトライナー、中央に 3D ビュー、右にプロパティと UV・テクスチャを置き、モードは「編集」と「描画」の2つです。タブは作らず、1ページで開くモデルは1つです。別のモデルはブラウザの別タブや別ウィンドウで開きます。ワークスペースのモデル一覧は / のページに出し、新規作成もそこで行います。

![エディタ画面の配置：Blockbench と同じ並びにし、ロックの状態は常に上の帯に出す](images/editor-layout.png)

ロックの状態は、上の帯と下のステータスバーに常に表示します。Claude がロックを持っている間、編集用の道具はグレーアウトします。それでも、選択とカメラ操作はできます。

- **描画の道具**：ペン、消しゴム、塗りつぶし、グラデーション、スポイト、直線、矩形。レイヤーは最初の版では入れません。グラデーションは、起点と同じ色でつながった範囲を、ドラッグの起点（メインの色）から終点（サブの色）へなめらかに塗ります（右ボタンで逆、Shift で 45° 刻み、離すと確定）。キーは割り当てません（Blockbench にも既定のキーがない）。
- **選択の共有**：人間が選んだパーツは、Claude が `query`（selection）で読めます。「これをもう少し太くして」が通じます。
- **Claude の変更の強調**：Claude が直前に触ったパーツを、しばらく色付きで強調します。
- **Claude の作業をカメラで追う**：Claude が変えた場所へ、3D ビューのカメラが動きます。画面に収まっていれば動かず、はみ出せばモデル全体を映し、小さすぎるパーツには寄ります。塗った面が裏を向いているときや、変えたパーツがほかのパーツの陰にあるときは、見える向きへ回ります。Claude が `render` でモデルを確かめたときは、その角度へカメラを回し、モデル全体を映します（`sheet` では最初の iso の角度）。自分でカメラを動かすと一時停止し、ロックの帯の「追従を再開」を押すか、Claude のロックが終わると戻ります。オンとオフは、Claude の編集中にロックの帯で切り替えます（既定はオン）。
- **ショートカット**：Blockbench の既定の割り当てに揃えます（下の表）。
- **強制解除のダイアログ**：「Claude の作業を止めて編集権を取りますか？ Claude のこれまでの変更は残ります」という文面にします。既定のボタンは「キャンセル」です。

### ショートカット

Blockbench のソースコード（[GitHub の master ブランチ](https://github.com/JannisX11/blockbench)、2026-12-03 時点）から読み取った既定のキーです。macOS では Ctrl を Cmd に、Delete を Backspace に読み替えます。「ソース（要約経由）」は、長いファイルを要約を通して読んだもので、原文では確かめていません。

| 操作 | キー | 確認元 |
| --- | --- | --- |
| 移動 | V | [main\_tools.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/interface/main_tools.ts) |
| リサイズ | S | 同上 |
| 回転 | R | 同上 |
| 原点（ピボット） | P | 同上 |
| 道具を一時的に切り替え | Space | 同上 |
| サイドバーの表示切替 | Ctrl+B | 同上 |
| ペン | B | [painter.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/texturing/painter.js)（要約経由） |
| 消しゴム | E | 同上（要約経由） |
| 図形（直線・矩形） | U | 同上（要約経由） |
| 範囲選択 | M | 同上（要約経由） |
| 元に戻す / やり直す | Ctrl+Z / Ctrl+Y | [undo.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/undo.js) |
| コピー / 切り取り / 貼り付け | Ctrl+C / Ctrl+X / Ctrl+V | [copy\_paste.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/copy_paste.js) |
| 複製 | Ctrl+D | [shared\_actions.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/interface/shared_actions.ts) |
| 削除 | Delete | 同上 |
| 名前の変更 | F2 | 同上 |
| すべて選択 / 選択の反転 | Ctrl+A / Ctrl+I | 同上 |
| カメラ：初期 / 下 / 南 / 北 / 東 / 上 / 西 | テンキー 1 / 2 / 4 / 6 / 7 / 8 / 9 | [preview.ts](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/preview/preview.ts)（要約経由） |
| 透視投影と平行投影の切替 | テンキー 5 | 同上（要約経由） |
| 表示モードの選択（ワイヤーフレームなど） | Z | 同上（要約経由） |
| ピクセルグリッドの表示切替 | G | 同上（要約経由） |
| 保存 | Ctrl+S | [io.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/io/io.js) |
| グループの追加 | Ctrl+G | [group.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/outliner/types/group.js) |
| 選択したもの以外を隠す | I | [outliner.js](https://raw.githubusercontent.com/JannisX11/blockbench/master/js/outliner/outliner.js) |
| 塗りつぶし | F | Tsumiki 独自 |
| スポイト | K（描画中に Alt を押している間も） | Tsumiki 独自（Alt は Blockbench と同じ） |

- **Blockbench に既定のキーがない操作**：塗りつぶし、スポイト、キューブの追加、表示/非表示の切替、編集・描画モードの切替。塗りつぶしは F、スポイトは K にしました（G と I は Blockbench で使われているため）。それ以外はボタンで行います。
- **追加の調査**：保存、キューブの追加、グループの追加、モードの切替は、[research.md](research.md) の2の追記で確かめました。I の「隠す」は、Tsumiki では表示だけの切り替えです。

## セキュリティと公開

誰でも入れて使える前提で、外部から操作されない作りにします。

### セキュリティ

- 待ち受けは `127.0.0.1` のみ。
- MCP にはトークンを付ける。トークンは \~/.tsumiki/ に本人だけが読める形で置き、中継役が読んで付ける。.mcp.json やリポジトリには入れない。トークンのない呼び出しは拒否する。
- HTTP と WebSocket で `Origin` と `Host` を確認する。悪意のある Web ページから localhost を操作される攻撃（DNS リバインディング）への対策。
- ファイルの読み書きは、ワークスペース（Mod のソースフォルダ）の中だけに制限する。`?model=` に `..` を含むパスや絶対パスを渡されても、外には出ない。
- URL のモデル ID はファイルのパスそのもので、秘密ではない。アクセス制限には使わず、守りは上の4つで行う。

### 公開

- ライセンスは MIT。
- Blockbench のコード、アイコン、UI 素材は使わない。名前に「Blockbench」を入れない。
- 「Mojang 非公式」と明記する。バニラのテクスチャなどゲームの素材は、サンプルとしても同梱しない。
- Windows / macOS / Linux 向けのバイナリを GitHub Releases で配る。
- MCP は標準の仕組みなので、Claude 以外のクライアントからも使える。
- Claude Code 向けには、MCP の設定と使い方のスキルをプラグインにまとめ、1行でインストールできるようにする。

## 開発フェーズ

最初の段階で「Claude が作ったモデルが横に出る」ところまで作り、そこから人間の編集、テクスチャ、書き出しの順に広げます。

1. **土台**：Go の常駐プロセス、ワークスペースと複数モデルを扱えるデータモデル、`.bbmodel` の読み書き、MCP の `model` / `query` / `edit` / `help`、モデルごとのロック、モデル一覧ページと表示だけのビューア（`?model=`）、WebSocket での反映、単色の `render`
   - 到達点：Claude が作ったエンティティが、内蔵ブラウザにリアルタイムで表示される
2. **人間の編集**：アウトライナー、移動・回転・拡大のハンドル、プロパティ欄、undo/redo、選択の共有、人間側のロックと強制解除
   - 到達点：人間と Claude が交代で同じモデルを編集できる
3. **テクスチャ**：UV エディタ（Box UV と面ごとの UV）、6つの描画道具、3D 上で描く機能、MCP の `texture`、テクスチャ付きの `render`
   - 到達点：Claude と人間の両方がテクスチャを描ける
4. **ブロック・アイテムの書き出し**：ブロックとアイテムの JSON モデルを、ワークスペースの `assets` に書き出す
   - 到達点：ブロックとアイテムのモデルを Mod でそのまま使える
5. **公開の準備**：セキュリティ対策の仕上げ、各 OS 向けのビルド、説明書、Claude Code プラグイン化
6. **アニメーションと Java 書き出し**（後回し）：アニメーション、Java の `LayerDefinition` の書き出し、Blockbench が書き出した Java コードの読み込み
   - 到達点：エンティティを Mod でそのまま使える。それまでのエンティティは `.bbmodel` で保存し、Java コードへの変換は Blockbench で行う

## 未決事項

- [x] 塗りつぶしとスポイトのショートカット：F と K に決めた
- [x] 保存、キューブの追加、グループの追加、表示/非表示の切替、モード切替の Blockbench での既定キーを確認する：保存は Ctrl+S、グループの追加は Ctrl+G、ほかは既定キーなし
- [ ] Java の書き出しで、`LayerDefinition` だけを出すか、レンダラーの登録コードまで出すか（アニメーションの段階で決める）
