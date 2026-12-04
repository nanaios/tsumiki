# 実装の進み具合と残りの作業

最終更新：2026-12-04

設計資料（[spec.md](spec.md)）をもとに実装を進めています。この文書は、続きを始めるときに読むためのメモです。細かい取り決めは [contract.md](contract.md)（英語）にあります。

## 進め方の決まり

- 実装は Claude Code のサブエージェントに分担させています。各エージェントは contract.md に従い、自分の担当フォルダだけを書き換えます。
- サブエージェントは同時に2つまで（多くても3つ）にします。仕事を小さく分け、1組が終わってから次の組に進みます。使用量を抑えるためです。
- 1組が終わるたびに、`go vet`、`go test -race`、`svelte-check`、`vitest` を自分で回して確かめます。

## 状態（2026-12-04）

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
| `internal/core`（操作の受付：ロック、履歴、イベント） | 雛形だけ（API と説明のみ） |
| `internal/mcpserver`（MCP ツール6個と help） | 雛形だけ |
| `internal/server`（HTTP、WebSocket、セキュリティ） | 雛形だけ |
| `internal/relay`、`cmd/tsumiki`（中継役、CLI） | 雛形だけ |
| `web/src` の画面の枠（レイアウト、アウトライナー、プロパティ、ロックの帯、ステータスバー、ショートカット、コピーと貼り付け、モデル一覧） | 完成。テストあり |
| `web/src/viewport`（3D ビュー） | 途中。`math.ts`、`meshdata.ts`、`strings.ts` まで。`Viewport.svelte` は雛形 |
| `web/src/uv` と `web/src/lib/paint.ts`（UV とテクスチャの画面、描画の道具） | 途中。`paint.ts` の描画処理とテストはある。`UVPanel.svelte` は雛形 |
| プラグイン、CI、リリース、ビルドの手順、説明書 | 書いてある（動作は未確認） |

2026-12-04 の確認：`go vet ./...` が通り、完成した7つのパッケージは `go test -race` が通ります。web は `svelte-check` でエラーが0件、`vitest` の273件が通ります。

## 残りの作業

1組ずつ、2つのサブエージェントで進めます。各エージェントへの指示の原文は、下の付録にあります。

1. **第4組**：`internal/core` と `web/src/viewport`
   - core：contract.md の5と6（ロック、履歴、イベント、Manager）。依存するパッケージはすべてできています。
   - viewport：contract.md の14。途中のファイルを活かして続きを書きます。
2. **第5組**：`internal/mcpserver` と `internal/server`
   - mcpserver：contract.md の7（ツールの入出力と help の文章）。
   - server：contract.md の11と12。WebSocket のメッセージは `web/src/lib/types.ts` のとおりにし、Host、Origin、トークンを確かめます。
3. **第6組**：`internal/relay` と `cmd/tsumiki`、そして `web/src/uv`
   - relay と CLI：contract.md の13。バイナリを作って全体をつなぐ e2e テストも書きます。
   - uv：UV パネルを作り、`paint.ts` を仕上げます。`internal/paint` の操作ごとのテストも足します。
4. **つないで動かす**（サブエージェントを使わずに行う）：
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

## 引き継ぎ事項

終わった担当から、これからの担当への申し送りです。

- **export から core へ**：`JSONModel` は、変換が成功したあとで、補助ファイルごとに `Target.Exists` を1回ずつ呼びます。core の `ExportJSON` は、`Exists` を包んで true を返したパスを集めれば、スキップしたファイルの一覧になります。
- **workspace から relay へ**：常駐プロセスが同じワークスペースのものかを確かめるときは、`==` ではなく `workspace.SamePath` を使います。`c:\` と `C:\` のような書き方の違いで、プロセスが2つ起動するのを防ぐためです。
- **render から mcpserver へ**：`render.Normalize` で、既定値を埋めた Options が得られます。返答の1行目の「`[id] rendered <view> <size>px (<show>)`」に使います。知らない ID には INVALID_OP ではなく NOT_FOUND を返します。
- **render から viewport へ**：下からの視点（bottom）は yaw 180、pitch -90 で、画像の上が南になります。エディタのカメラも同じ向きにします。
- **画面の枠から viewport、uv へ**：`Editor.svelte` は、`Viewport` と `UVPanel` を props なしで置いています。
- **契約からの小さな逸脱**（各パッケージのコメントにも書いてあります）：
  - ops：`mirror_copy` で y 軸か z 軸に沿って反転するときは、UV を幾何的に正しい向きに反転します。`set_model` は面ごとの UV を拡大縮小せず、UV がはみ出すと警告します。
  - bbmodel：書き出し先のパスがないテクスチャだけは、画素が失われないよう `source`（データ URL）で埋め込みます。
  - workspace：`init` のオプションで明示した値は、既存の設定を上書きします。ホームフォルダの `~/.tsumiki` はワークスペースとして扱いません。壊れた `workspaces.json` は `.broken` という名前に変えて退避し、作り直します。

## 付録：残りの担当への指示（原文、英語）

各担当のサブエージェントに渡す指示です。どれも、次の共通の前置きを前提にしています。

- contract.md の第0節の決まりに従う。
- 担当外のファイルは触らず、雛形の API を変えず、依存を増やさない。
- 自分のパッケージだけをビルド・テストする。
- Blockbench のコードを写さない。
- 前の作業が途中で止まった部分は、残っているファイルを読んで続きを書く。

`<GOMODCACHE>` は `go env GOMODCACHE` が示すフォルダです。

### core

```text
YOUR TASK: package internal/core — the operation desk: Manager and Document (contract sections 5 and 6 are the
heart of your spec; also read sections 3, 4, 7, 11 to understand how mcpserver and server will call you). The
stub internal/core/core.go is your API — implement every function with exactly these signatures. You OWN
internal/core/**. The packages internal/{model,bbmodel,ops,paint,export,workspace} are implemented: read their
code and tests and use them (bbmodel.Load/Save with the workspace as Paths and workspace.ModelPath/SidePath;
ops.Apply; paint.Apply with Env{TexturePath: ws.TexturePath(kind, name), Exists: ws.Exists}; export.JSONModel).
Requirements:
- Concurrency: one state mutex per Document; Manager map guarded separately; loading a model once even under
  concurrent Get calls; events delivered in order outside the state lock (e.g. an event mutex + queue);
  subscribers must not block you. go test -race must pass with concurrent editors.
- Transactions: Edit = lock check → ops.Apply on the current model → if Lines empty: no-op (no rev, no event)
  → history entry (structure before/after + nothing for pixels) → commit → op log → EventUpdate (Doc, Touched,
  no patches). Paint = lock check unless paint.ReadOnly → paint.Apply → history entry with rect patches computed
  from the old/new images of each Changed rect (copy the before/after sub-images), full images for Replaced
  textures and for textures removed → commit → EventUpdate with Patches (after pixels) and Full (PNG). Undo/Redo
  restore structure + pixels exactly (test byte-exactness) and send EventUpdate with the restored rects/fulls.
  Caps (200 entries, 256 MiB). Labels: given or generated.
- Locks exactly as section 5 (auto-acquire, extend, label, expiry from ws.Config.Lock, human holder = any human
  client, Request/RequestNote, ForceTake + one-shot LOCK_LOST with a summary of op log entries since the loss,
  ClaimLockLost, Touch), Info, Snapshot (PNG-encode textures), Selection (drop unknown IDs), Log.
- Manager: Get (load via bbmodel; NOT_FOUND when missing; validate the ID; mark access), Create (ID must be
  "<kind>/<name>"-like or any valid ID; name from the last segment; kind defaults; create the file immediately
  via Save; ALREADY_EXISTS), List (workspace.ListModels + loaded state), SubscribeList, Tick (expire locks
  with EventLock; unload docs with no viewers, free lock and no access for unload_minutes: save if unsaved,
  EventClosed, remove), SaveAll, Close, LastActivity, SetClock, Start (1 s ticker).
- ExportJSON writes files via ws.Resolve (atomic) and returns written/skipped; entity → NOT_IMPLEMENTED.
  SavedPaths returns the bbmodel and PNG paths (workspace-relative).
Tests (go test -race ./internal/core/, temp workspace with TSUMIKI_HOME set to a temp dir): create/get/edit/paint/
save/reload round trip; undo/redo of edits and paints (pixel-exact) and of create texture; history caps; all
lock rules incl. expiry via SetClock+Tick, other Claude, human vs Claude, ForceTake → LOCK_LOST once with
summary, Request; events order and content; unload after idle with save; concurrent Edit calls from several
goroutines; Info content.
```

### viewport

```text
YOUR TASK: the 3D viewport (three.js, WebGL2). Contract section 14 (and 2 for geometry conventions); read
web/src/lib/* first (editor.svelte.ts, types.ts, geometry.ts, textures.ts, boxuv.ts, paint.ts API).
You OWN: web/src/viewport/** only (Viewport.svelte, plus any .ts modules, strings.ts, and *.test.ts).
Viewport.svelte takes no props, fills its parent (position:absolute; inset:0), and reads/drives \`editor\`.
Build:
1. Renderer: THREE.WebGLRenderer (antialias, devicePixelRatio), ResizeObserver, render on demand (rAF only
   while something changes or controls are moving), dispose everything on unmount, handle context loss.
2. Scene: background matching the dark theme; ground grid (one line per block = 16 px, faint pixel subgrid
   near the origin), axis hints (small colored X/Z lines at the origin), a 16x16x16 block outline for block/item
   models; lights for Lambert shading (hemisphere + directional) — or MeshBasic with baked per-face shading.
3. Model meshes built from editor.doc: hierarchy of Object3D pivots mirroring groups (group pivot at its origin,
   relative to the parent group's origin, rotation in radians with order 'ZYX' — matches R = Rz*Ry*Rx), each cube
   a pivot at cube.origin with its rotation and a BufferGeometry of 6 quads built with faceCorners /
   faceUVCorners from lib/geometry.ts (inflate included); UV = (u / texture_size[0], v / texture_size[1]) with
   DataTexture flipY=false (see the header of lib/textures.ts); disabled faces omitted; entity models use
   textures[0] for every face; faces without texture use a neutral material. One material per texture
   (THREE.DataTexture on TextureBuffer.data.data, NearestFilter, alphaTest 0.05 or transparent for alpha), with
   needsUpdate when editor.texVersion changes. Rebuild efficiently on doc updates (keyed by ID; reuse when
   unchanged). Respect visibility (effectiveVisible) and editor.isolated.
4. Display modes editor.display: textured / solid (flat color per cube, shaded) / wireframe (edges only).
   Selection outlines in --accent blue; Claude highlights (editor.isHighlighted) as orange (#ffb02e) outlines
   that fade out (HIGHLIGHT_MS); hidden parts not drawn.
5. Camera: PerspectiveCamera and OrthographicCamera, toggle (numpad 5 → editor.onViewCommand
   'toggle_projection'), OrbitControls from three/examples/jsm (left rotate, right pan, wheel zoom, Shift+left
   zoom), presets via editor.onViewCommand: initial (front-right above, framing the model), bottom, south
   (camera at +Z), north (camera at -Z), east (+X), top, west (-X); focus_selection. Initial framing fits the
   model's bounds.
6. Selection: click (pointerdown/up without drag) raycasts cubes: select (editor.select), Ctrl/Cmd toggle,
   Shift add, empty space clears. Hover highlight is a plus.
7. Edit gizmos (mode 'edit', editor.canEdit, something selected): TransformControls from three/examples/jsm:
   move (editTool 'move': translate; snap 1 px, Shift for 0.25 px): one cube → set from and origin moved by the
   delta; a group or several parts → set with "move":[dx,dy,dz] for the ids; resize ('resize'): change size
   along one axis by dragging (custom per-axis handles or TransformControls scale converted to size, anchored so
   the opposite face stays put; integer snap, Shift 0.25); rotate ('rotate'): rotation of the selected group
   (entity) or cube (block/item: single axis, 22.5 degree steps; entity cubes cannot rotate — show a toast
   using your strings when tried); pivot ('pivot'): moves origin only. At drag start: if !(await
   editor.acquireLock()) cancel; editor.touch() while dragging; at the end ONE editor.sendEdit([...], label).
   The local preview may move the three.js objects but never mutate editor.doc. Escape cancels a drag.
8. Paint mode (editor.mode 'paint'): pointer on the model raycasts the face, converts the hit to texture pixel
   coordinates of the face's texture (from the intersection uv: x = floor(uv.x * width), y = floor(uv.y *
   height) with the DataTexture convention) and calls paintBegin/paintMove/paintEnd from ../lib/paint
   (button 2 = secondary color; Alt = eyedropper handled by paint.ts). Painting has priority over orbit when
   the pointer starts on the model; on empty space the left drag orbits. Pixel grid overlay on textured faces
   when editor.showGrid in paint mode is a plus. Disable painting when !editor.canEdit.
9. Strings in web/src/viewport/strings.ts (ja/en, see contract section 14).
Verify: cd web && npx svelte-check --tsconfig ./tsconfig.json (0 errors and no warnings in your files);
write vitest tests for your pure functions (geometry building, pixel conversion, snapping) and run them with
npx vitest run src/viewport. Do NOT run vite build. paint.ts is being written by another engineer: code
against its exported API only.
```

### mcpserver

```text
YOUR TASK: package internal/mcpserver — the six MCP tools, their help topics and the daemon's MCP server.
Contract section 7 is your spec (also read 3, 4, 5 and the doc comments of internal/core/core.go). The stub
internal/mcpserver/mcpserver.go is your API. You OWN internal/mcpserver/**. internal/core and all lower packages
are implemented — read their code. Read the go-sdk v1.9.0 API in the module cache
(<GOMODCACHE>\github.com\modelcontextprotocol\go-sdk@v1.9.0\mcp: server.go AddTool,
tool.go, protocol.go CallToolResult/ImageContent/TextContent, shared.go RequestExtra.Header, ServerSession.ID).
Requirements:
- Tools(): the six *mcp.Tool with short descriptions and input schemas generated from Go structs
  (jsonschema.For with description tags); the same definitions are used by New (register with mcp.AddTool or
  Server.AddTool + your own decoding — either way the relay registers Tools() with raw handlers, so the schemas
  must be complete). ops are arrays of objects (pass them on as json.RawMessage).
- Connection key: req.Extra.Header.Get(ConnectionHeader), else req.Session.ID(), else "anonymous"; selected model
  per key (clean up keys of ended sessions when keyed by session ID). Actor{Kind: core.Claude, ID: key}.
- Every tool on a model: resolve the model (arg or selection; NO_MODEL_SELECTED), Manager.Get, ClaimLockLost →
  LOCK_LOST result, Touch, then the action. All output formats exactly as in section 7 (outline format
  including column alignment like the spec example, paging, element JSON lines, selection, textures,
  uv_layout with overlap/outside detection, info summary, list, edit/texture results with aliases, render image +
  text). Errors: isError results "[id] CODE: message" + "next: ..." hints from the spec's error table.
- Help(topic): complete, accurate, compact docs for every topic in section 7 (they are Claude's only manual):
  workflow (list/select/new → query outline → edit with label → render to check → texture create + paint_face
  → render show=texture → save; the human may hold the lock; use lock_request; keep edits batched), coords
  (units, axes, front = north, entity Y conventions, rotations Z-Y-X, pivots), kinds (entity box UV, no cube
  rotation, block/item constraints), every op with every field and an example, uv (box layout formula,
  per-face), lock, errors, export (json now, java later), editor (URL, what the human sees).
- Instructions(): <= 600 chars as described.
- New(Options): mcp.NewServer(&mcp.Implementation{Name: ServerName, Version}, &mcp.ServerOptions{Instructions:
  Instructions()}), tools registered.
Tests (go test -race ./internal/mcpserver/): with a temp workspace + core.Manager and an in-memory client
(mcp.NewInMemoryTransports) — list/new/select/info/save/export, query outline (exact text for a small model),
element/selection/textures/uv_layout, edit with aliases, texture create/paint_face/read_region, render returns
an image, help topics non-empty and every topic in the index resolves, NO_MODEL_SELECTED, two connections with
different keys select different models (use the HTTP handler + header for this one: httptest server with
mcp.NewStreamableHTTPHandler and a client transport whose HTTPClient adds the header), LOCK_LOST once after
core ForceTake, LOCKED_BY_OTHER_CLAUDE.
```

### server

```text
YOUR TASK: package internal/server — HTTP server, WebSocket protocol, security, static files. Contract sections
11 and 12 are your spec; the WS message shapes are EXACTLY those in web/src/lib/types.ts (read it). The stub
internal/server/server.go is your API. You OWN internal/server/**. internal/core and lower packages are
implemented (read internal/core/core.go and its implementation). Use github.com/coder/websocket (v1.8.15; read
its API in <GOMODCACHE>\github.com\coder\websocket@v1.8.15). For tests that need an MCP
server, build a tiny one with mcp.NewServer and one tool (internal/mcpserver is being written concurrently — do
not depend on its behaviour).
Requirements: middleware for Host/Origin checks and bearer token (constant-time) exactly as section 12;
/mcp with mcp.NewStreamableHTTPHandler (stateful; record MCP activity time for the idle shutdown); /api/health
(Health JSON) and POST /api/shutdown (202 then graceful stop); static serving from Options.Static (index.html at
"/" only when the query has no surprises — "/" and "/index.html"; "/assets/*" with immutable caching; 404 for
others; placeholder page via webui-like bytes when Static is nil: accept a Placeholder []byte? — you may add an
exported field to Options ONLY if strictly needed; otherwise embed a minimal placeholder string in your
package), security headers and CSP with the actual port; WebSocket: accept with your own Origin check
(InsecureSkipVerify on the library check only after yours passed), read limit 64 MiB, per-client writer
goroutine with a bounded queue (close on overflow), hello/list/op/undo/redo/lock/select/save/export/touch/
resync/create handling, event → message translation (update then tex/tex_full with base64, lock with Owner
cleared, saved, selection, closed), models list via Manager.SubscribeList, errors as ack{ok:false,error} or
{"t":"error"}; ListenAndServe on 127.0.0.1 only, graceful shutdown (close WS, Manager.Close), idle shutdown per
config (no WS clients, no MCP request or Manager.LastActivity within idle_shutdown_minutes; check every 30 s;
make the interval overridable for tests via an unexported var).
Tests (go test -race ./internal/server/, temp workspace with TSUMIKI_HOME=t.TempDir()): Host and Origin
rejections (403), token (401) on /mcp and /api, health, shutdown, static + CSP headers, WS: hello → snapshot,
two clients receive update + tex after an op from one of them, ack errors (LOCKED_BY_CLAUDE after a Claude edit
via core directly), lock take/release, create, export, list subscription, unknown model → error message, idle
shutdown with a shortened interval, MCP endpoint reachable with token (initialize via an SDK client).
```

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
