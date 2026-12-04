# 実装の進み具合と残りの作業

最終更新：2026-12-04

設計資料（[spec.md](spec.md)）をもとに実装を進めています。この文書は、続きを始めるときに読むためのメモです。細かい取り決めは [contract.md](contract.md)（英語）にあります。

## 進め方の決まり

- 第3組までは Claude Code のサブエージェントに分担させました。各エージェントは contract.md に従い、自分の担当フォルダだけを書き換えます。
- サブエージェントは同時に2つまで（多くても3つ）にします。仕事を小さく分け、1組が終わってから次の組に進みます。使用量を抑えるためです。
- 第4組と第5組は、サブエージェントを使わずに実装しました（第4組はユーザーの指示）。次の組でどうするかは、始める前にユーザーに確かめます。
- 1組が終わるたびに、`go vet`、`go test -race`、`svelte-check`、`vitest` を自分で回して確かめます。

## 状態（2026-12-04、第5組のあと）

| 部分 | 状態 |
| --- | --- |
| `internal/model`（データモデル） | 完成。テストあり |
| `internal/workspace`（ワークスペース、パスの制限、ポートとトークン） | 完成。テストあり |
| `internal/bbmodel`（.bbmodel の読み書き、短い ID の対応表） | 完成。テストあり |
| `internal/ops`（形の操作） | 完成。テストあり |
| `internal/paint`（テクスチャの操作） | 完成。テストあり（操作ごとの細かいテストは足りない） |
| `internal/render`（PNG の描画） | 完成。テストあり |
| `internal/export`（JSON の書き出し） | 完成。テストあり |
| `internal/webui`（画面の埋め込み） | 完成 |
| `internal/core`（操作の受付：ロック、履歴、イベント） | 完成。テストあり（`-race` で並行編集も確認） |
| `internal/mcpserver`（MCP ツール6個と help） | 完成。テストあり |
| `internal/server`（HTTP、WebSocket、セキュリティ） | 完成。テストあり。実際のエディタ画面とつないで確かめた（下の「第5組で確かめたこと」） |
| `internal/relay`、`cmd/tsumiki`（中継役、CLI） | 雛形だけ |
| `web/src` の画面の枠（レイアウト、アウトライナー、プロパティ、ロックの帯、ステータスバー、ショートカット、コピーと貼り付け、モデル一覧） | 完成。テストあり |
| `web/src/viewport`（3D ビュー） | 完成。テストあり。サーバーなしの仮ページで、表示、選択、4つの編集ハンドル、描画、カメラを目で確かめた |
| `web/src/uv` と `web/src/lib/paint.ts`（UV とテクスチャの画面、描画の道具） | 途中。`paint.ts` の描画処理とテストはある。`UVPanel.svelte` は雛形 |
| プラグイン、CI、リリース、ビルドの手順、説明書 | 書いてある（動作は未確認） |

2026-12-04 の確認（第5組のあと）：`go vet ./...` が通り、完成した10のパッケージ（model、workspace、bbmodel、ops、paint、render、export、core、mcpserver、server）は `go test -race` が通ります。web は `svelte-check` でエラーも警告も0件、`vitest` の307件が通ります。

## 残りの作業

1組ずつ進めます。サブエージェントを使う場合の指示の原文は、下の付録にあります。

1. **第4組**（済み、2026-12-04）：`internal/core` と `web/src/viewport`
2. **第5組**（済み、2026-12-04）：`internal/mcpserver` と `internal/server`
3. **第6組**：`internal/relay` と `cmd/tsumiki`、そして `web/src/uv`
   - relay と CLI：contract.md の13。バイナリを作って全体をつなぐ e2e テストも書きます。
   - uv：UV パネルを作り、`paint.ts` を仕上げます。`internal/paint` の操作ごとのテストも足します。
4. **つないで動かす**（サブエージェントを使わずに行う。常駐プロセスと画面と MCP の組み合わせは第5組で一度確かめた）：
   1. web をビルドする（`npm run build`）。
   2. Go のバイナリを作る（`go build`）。
   3. テスト用の Mod フォルダで `tsumiki init` を実行する。`TSUMIKI_HOME` は一時フォルダにする。
   4. MCP で Claude 側の操作を一通り通す。
   5. 内蔵ブラウザで画面を確かめる。
5. **見直し**：2つのサブエージェント（Go 側と画面側）で、contract.md との食い違いを探して直します。
6. **仕上げ**：
   - `node scripts/notices.mjs` で `THIRD_PARTY_NOTICES.md` を作ります。
   - `usage.md` を実際の動きと照らし合わせます。
   - README の「現状」を更新します。

## 第5組で確かめたこと

一時的な起動用プログラム（core、mcpserver、server、ビルドした画面をつないだもの。確認後に削除）で、内蔵ブラウザの実際の画面と MCP クライアントを使って、次を確かめました。

- モデル一覧のページが WebSocket でつながり、Claude がモデルを作ると一覧がその場で更新される。
- エディタ画面にスナップショットが届き、アウトライナーと 3D ビューに出る。Claude の編集とテクスチャがその場で反映され、変更したパーツがオレンジに光る。ロックの帯に Claude のラベルと残り秒数が出る。
- 人間が強制解除してドラッグで動かすと、Claude の次の呼び出しに LOCK_LOST と変更の要約が1回だけ返る。
- Claude の `lock_request` が帯と通知に出て、「Claude に渡す」でロックが空き、Claude が続けて編集、保存できる。

## 引き継ぎ事項

終わった担当から、これからの担当への申し送りです。

- **workspace から relay へ**：常駐プロセスが同じワークスペースのものかを確かめるときは、`==` ではなく `workspace.SamePath` を使います。`c:\` と `C:\` のような書き方の違いで、プロセスが2つ起動するのを防ぐためです。
- **画面の枠から uv へ**：`Editor.svelte` は、`UVPanel` を props なしで置いています（`Viewport` も同じ置き方で動いています）。
- **mcpserver から relay へ**：
  - `Tools()` は呼ぶたびに新しい定義を返します。入力スキーマは完全で（ops はオブジェクトの配列）、常駐プロセス側も同じ定義で引数を厳しく読みます（知らない引数は INVALID_OP）。中継役は引数をそのまま転送すれば足ります。
  - `Help(topic)` と `HelpTopics()` で help を手元で答えられます。`Instructions()` は600文字以内です。
  - エラー結果は `[id] CODE: message` と、最後の行の `next: ...` です。モデルに結びつかないエラー（NO_MODEL_SELECTED など）には `[id]` を付けません。NO_WORKSPACE も `NO_WORKSPACE: ...` と `next: ...` の形に揃えてください。
  - 接続キーは `Tsumiki-Connection` ヘッダーで渡します。選択中のモデルとロックはキーごとに分かれます（テストあり）。
- **server から CLI へ**：
  - `server.New` には Workspace、Manager、MCP、ポート、16文字以上のトークンが要ります。`ListenAndServe` は、ctx の終了、`POST /api/shutdown`、アイドル停止のどれかで止まります。WebSocket を閉じ、`Manager.Close` で保存してから戻ります（保存に失敗したときだけエラーを返します）。テスト用に `Serve(ctx, listener)` もあります。
  - `Static` が nil のときは `webui.Placeholder()` のページを出します。`Manager.Start(ctx)` は CLI 側で呼んでください。
  - `ExtraOrigins`（TSUMIKI_DEV_ORIGINS）は、Origin としてだけでなく Host としても許します。Vite の開発サーバーのプロキシが Host をそのまま転送するためです。
- **server からつなぎの段階へ**：`internal/webui/ui/dist` は第5組で作り直しました（git の管理外）。画面を変えたら `npm run build` をやり直してください。
- **viewport から uv へ**：3D ビューの描画は `lib/paint.ts` の `paintBegin`、`paintMove`、`paintEnd`、`paintCancel`、`painting`、`brushOffset` だけを使います。名前や引数を変えないでください。
- **viewport からほかの画面へ**：3D ビューは `editor.onViewCommand` の `focus_selection` に対応しています。いまはこれを送るボタンもキーもありません。
- **契約からの小さな逸脱**（各パッケージのコメントにも書いてあります）：
  - ops：`mirror_copy` で y 軸か z 軸に沿って反転するときは、UV を幾何的に正しい向きに反転します。`set_model` は面ごとの UV を拡大縮小せず、UV がはみ出すと警告します。
  - bbmodel：書き出し先のパスがないテクスチャだけは、画素が失われないよう `source`（データ URL）で埋め込みます。
  - workspace：`init` のオプションで明示した値は、既存の設定を上書きします。ホームフォルダの `~/.tsumiki` はワークスペースとして扱いません。壊れた `workspaces.json` は `.broken` という名前に変えて退避し、作り直します。
  - core：空の `ops` の `Edit` は INVALID_OP です。`Request` は Claude だけ、`ForceTake` は人間だけが使えます（ほかは INVALID_OP）。Windows と macOS では、`Get` は大文字と小文字だけが違う ID でも読み込み済みのモデルを返します（同じファイルを2つ開かないため）。Claude の `Edit` は、操作の検証より先にロックを取ります（失敗した呼び出しでもロックは残り、60秒で切れます）。
  - mcpserver：query の outline の列は、2つの空白で区切って揃えます（spec の例とは空白の数が少し違います）。outline と element では、知らない ID は NOT_FOUND にします。ツールの引数は厳しく読み、知らない引数は INVALID_OP にします。モデルに結びつかないエラーには `[id]` を付けません。
  - server：ExtraOrigins の Host も許します（上記）。HTML には `X-Frame-Options: DENY` も付けます。画面がビルドされていないときの案内ページは、webui パッケージのものを使います（Options は変えていません）。

## 付録：残りの担当への指示（原文、英語）

各担当のサブエージェントに渡す指示です。第4組と第5組（core、viewport、mcpserver、server）の指示は、終わったので消しました（git の履歴に残っています）。どれも、次の共通の前置きを前提にしています。

- contract.md の第0節の決まりに従う。
- 担当外のファイルは触らず、雛形の API を変えず、依存を増やさない。
- 自分のパッケージだけをビルド・テストする。
- Blockbench のコードを写さない。
- 前の作業が途中で止まった部分は、残っているファイルを読んで続きを書く。

`<GOMODCACHE>` は `go env GOMODCACHE` が示すフォルダです。

### relay

```text
YOUR TASK: package internal/relay and the CLI cmd/tsumiki. Contract section 13 is your spec (also 7 for the
tool behaviour and 12 for the daemon API). Stubs: internal/relay/relay.go, cmd/tsumiki/main.go. You OWN
internal/relay/** and cmd/tsumiki/**. Everything else is implemented: read internal/{workspace,core,mcpserver,
server,webui} and the go-sdk v1.9.0 sources (module cache <GOMODCACHE>\github.com\
modelcontextprotocol\go-sdk@v1.9.0\mcp: client.go, streamable.go StreamableClientTransport, transport.go
StdioTransport/CommandTransport, server.go AddTool).
Requirements:
- relay.Run: stdio MCP server (mcp.StdioTransport) with mcpserver.Tools() registered via Server.AddTool raw
  handlers, Instructions from mcpserver; help answered locally with mcpserver.Help; other tools forwarded to
  the daemon via an SDK client session (StreamableClientTransport with an http.RoundTripper adding
  "Authorization: Bearer <token>" and mcpserver.ConnectionHeader: <relay key>; DisableStandaloneSSE true);
  lazy workspace discovery per call with the NO_WORKSPACE error result; EnsureDaemon (detached spawn with
  per-OS files spawn_windows.go / spawn_other.go, health check with token, version check + StopDaemon, port
  reallocation when the port is taken by something else, wait up to 15 s); retry-once on certain transport
  failures with replay of the last model select; clean shutdown on stdin EOF (close the client session).
  StopDaemon, Status. Logging to stderr only (stdout is the MCP channel!) — or to a log file.
- cmd/tsumiki: subcommands init (with flags and --mcp-json merge), mcp (start dir from TSUMIKI_WORKSPACE /
  CLAUDE_PROJECT_DIR / cwd), serve (--workspace, --log-file; build workspace.Open + Register, core.NewManager,
  mcpserver.New with EditorURL "http://127.0.0.1:<port>/?model=<url-escaped id>", server.New with Static from
  webui.Dist() (nil when not built), ExtraOrigins from TSUMIKI_DEV_ORIGINS, Manager.Start, ListenAndServe, stop
  on SIGINT/SIGTERM; JSON slog to the log file), open [model] [--browser], status, stop, version, help. Clear
  usage text; exit codes; errors to stderr. version via -ldflags "-X main.version=...".
- End-to-end test (cmd/tsumiki/e2e_test.go): go build the binary into t.TempDir(), make a temp mod folder with
  a fabric.mod.json, run "tsumiki init", then connect an MCP client with mcp.CommandTransport running
  "tsumiki mcp" (env: TSUMIKI_HOME=temp, CLAUDE_PROJECT_DIR=mod folder), list tools (six), call model new
  (entity/wolf), edit add_group/add_cube, query outline, texture create + paint_face, render (image), model save
  (files exist on disk), then tsumiki stop; also a relay run with no workspace returns NO_WORKSPACE and help
  works. Skip the e2e test with -short. Always stop the spawned daemon (t.Cleanup).
Tests: go test -race ./internal/relay/ ./cmd/tsumiki/ (unit tests for relay with an httptest daemon stand-in:
header injection, NO_WORKSPACE, local help, retry on 404 session), plus the e2e test.
```

### uv

```text
YOUR TASK: the UV / texture panel and the shared painting engine. Contract sections 4 and 14; read
web/src/lib/* first (editor.svelte.ts, types.ts, textures.ts, boxuv.ts, geometry.ts, paint.ts stub).
You OWN: web/src/uv/** (UVPanel.svelte and any components/modules/strings.ts/tests) and web/src/lib/paint.ts
(+ web/src/lib/paint.test.ts). Keep paint.ts's exported API exactly (the 3D viewport uses it).
Build:
1. paint.ts: tools from editor.paintTool: pen (square brush of editor.brushSize, primary color for button 0,
   secondary editor.color2 for button 2), eraser (transparent), fill (flood fill, 4-connected, tolerance 0 —
   same semantics as the server's flood_fill), picker (sets editor.color / color2 from the pixel), line and rect
   (preview while dragging, restored from a snapshot on each move; Shift constrains: 45-degree lines / squares;
   rect outline by default, filled when a "fill shapes" option you add is on; 1 px like the server). Alt held
   while painting picks colors. Local pixels change at once in the TextureBuffer (then buf.changed() and
   editor.texVersion++); at the end send ONE editor.sendTexture(tex, ops, label): pen/eraser → {"op":"pixels",
   "points":[[x,y,color],...]} (deduplicated), fill → flood_fill, line → line, rect → rect. Do nothing (and
   restore) when !editor.canEdit. Call editor.touch() during strokes. Colors are "#rrggbb"/"#rrggbbaa" strings
   (lib/textures.ts parseColor/formatColor). The server's patches then overwrite the preview; if the ack fails
   the editor resyncs.
2. UVPanel.svelte (fills its parent): header with texture selector (editor.activeTexture; textures of
   editor.doc), "+ texture" (create: name — lowercase resource name — and size defaulting to the model's
   texture_size, via sendTexture with {"op":"create",...}), resize (canvas/scale), color swatches: primary and
   secondary (input type=color + alpha slider), the texture's named palette (click picks; "+" adds the current
   color with a name via {"op":"palette","set":{...}}), brush size; paint tool buttons when editor.mode is
   'paint'. When the model has no texture: a message and the create button.
3. The 2D canvas: the texture drawn with nearest-neighbour scaling (TextureBuffer.canvas()), checkerboard behind
   transparency, zoom with the wheel around the cursor, pan with right/middle drag, fit-to-panel button,
   pixel grid when editor.showGrid and zoom >= 4, outline of the UV space (texture_size) when it differs from
   the image size. Redraw when editor.texVersion / doc / selection change.
4. UV rectangles (edit mode): for the selected cubes, draw each face's UV rectangle (labels N E S W U D; faces of
   other cubes faint). Box UV (entity): dragging a selected cube's layout moves its uv_offset (integer snap) →
   one set {"uv_offset":[u,v]} at the end; per-face (block/item): drag a face rect to move it and its corner
   handles to resize (snap to 1 UV unit, Shift 0.25) → set {"faces":{"north":{"uv":[...]}}}; buttons "auto UV"
   (auto_uv for the selection) and, per face, texture assignment (select of the model's textures) and UV
   rotation (0/90/180/270). Use acquireLock at drag start and touch while dragging, like the viewport.
5. Paint mode: painting on the canvas through paint.ts (pixel = floor of image coordinates).
6. Strings in web/src/uv/strings.ts (ja/en, see contract section 14).
Verify: cd web && npx svelte-check --tsconfig ./tsconfig.json (0 errors, no warnings in your files) and
vitest tests for paint.ts algorithms (pen points with brush size, Bresenham line identical to the server's 1 px
line, rect outline/fill, flood fill with tolerance, op generation) run with npx vitest run src/lib/paint.test.ts
src/uv. Do NOT run vite build.
```
