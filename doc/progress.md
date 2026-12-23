# 実装の進み具合と残りの作業

最終更新：2026-12-15

設計資料（[spec.md](spec.md)）をもとに実装を進めています。この文書は、続きを始めるときに読むためのメモです。細かい取り決めは [contract.md](contract.md)（英語）にあります。

## 進め方の決まり

- 第3組までは Claude Code のサブエージェントに分担させました。各エージェントは contract.md に従い、自分の担当フォルダだけを書き換えます。
- サブエージェントは同時に2つまで（多くても3つ）にします。仕事を小さく分け、1組が終わってから次の組に進みます。使用量を抑えるためです。
- 第4組から第6組と「つないで動かす」段階は、サブエージェントを使わずに進めました（第4組はユーザーの指示）。次の段階でどうするかは、始める前にユーザーに確かめます。
- 1組が終わるたびに、`go vet`、`go test -race`、`svelte-check`、`vitest` を自分で回して確かめます。

## 状態（2026-12-05、UI の改良の第1弾のあと）

すべての部分の実装が終わり、実際の Claude Code とつないで動かす確認もほぼ済みました。2026-12-05 に UI の改良の第1弾を行いました（下の「残りの作業」の6）。2026-12-06 に、Claude の作業をカメラで追う機能を足しました（下の「残りの作業」の9）。残りは、ゲームでの確認、Go 側の見直し、画面側の見直し、仕上げと、使用感のテストで見つかった課題（下の「残りの作業」の10）です。2026-12-07 に、テクスチャにシンプルなグラデーションを付ける案を検討し、同じ日に実装しました（下の「残りの作業」の11）。同じ日に、Claude が `render` で見た角度へカメラを回す機能（下の「残りの作業」の12）と、ブロックとアイテムの見え方（`display`）を設定する「見え方」タブ（13）も足しました。

| 部分 | 状態 |
| --- | --- |
| `internal/model`（データモデル） | 完成。テストあり |
| `internal/workspace`（ワークスペース、パスの制限、ポートとトークン） | 完成。テストあり |
| `internal/bbmodel`（.bbmodel の読み書き、短い ID の対応表） | 完成。テストあり |
| `internal/ops`（形の操作） | 完成。テストあり |
| `internal/paint`（テクスチャの操作） | 完成。テストあり（第6組で操作ごとのテストを足した。網羅率 91%） |
| `internal/render`（PNG の描画） | 完成。テストあり |
| `internal/export`（JSON の書き出し） | 完成。テストあり |
| `internal/webui`（画面の埋め込み） | 完成 |
| `internal/core`（操作の受付：ロック、履歴、イベント） | 完成。テストあり（`-race` で並行編集も確認） |
| `internal/mcpserver`（MCP ツール6個と help） | 完成。テストあり |
| `internal/server`（HTTP、WebSocket、セキュリティ） | 完成。テストあり。実際のエディタ画面とつないで確かめた（下の「第5組で確かめたこと」） |
| `internal/relay`（中継役） | 完成。テストあり（仮の常駐プロセスを相手に、ヘッダー、NO_WORKSPACE、help、再起動後の再接続と再選択） |
| `cmd/tsumiki`（CLI） | 完成。テストあり。バイナリを作って全体をつなぐ e2e テストも通る（`-short` で省ける） |
| `web/src` の画面の枠（レイアウト、アウトライナー、プロパティ、ロックの帯、ステータスバー、ショートカット、コピーと貼り付け、モデル一覧） | 完成。テストあり。2026-12-05 に UI を改良した（[ui-guidelines.md](ui-guidelines.md)） |
| `web/src/viewport`（3D ビュー） | 完成。テストあり。サーバーなしの仮ページで、表示、選択、4つの編集ハンドル、描画、カメラを目で確かめた。2026-12-06 に「カメラで追う」（`follow.ts`）を足し、2026-12-07 に Claude の `render` の角度へ回る動きを足した |
| `web/src/uv` と `web/src/lib/paint.ts`（UV とテクスチャの画面、描画の道具） | 完成。テストあり。実際の画面で動きを確かめた（下の「第6組で確かめたこと」） |
| プラグイン（`plugins/tsumiki`） | 実際の Claude Code で読み込めることを確かめた（`--plugin-dir`。下の「つないで動かす段階で確かめたこと」）。2026-12-07 に、tsumiki を自動で落とす起動役を足した（下の「残りの作業」の14）。GitHub からの導入は、push したブランチで確かめた。macOS と Linux は CI のテストだけ |
| CI、リリース、ビルドの手順、説明書 | 書いてある（動作は未確認） |

2026-12-04 の確認（つないで動かす段階のあと）：`go vet ./...` が通り（Linux と macOS 向けにも vet した）、12のパッケージすべて（cmd/tsumiki の e2e を含む）で `go test -race ./...` が通ります。web は `svelte-check` でエラーも警告も0件、`vitest` の309件が通ります。

## 残りの作業

1. **第4組**（済み、2026-12-04）：`internal/core` と `web/src/viewport`
2. **第5組**（済み、2026-12-04）：`internal/mcpserver` と `internal/server`
3. **第6組**（済み、2026-12-04）：`internal/relay` と `cmd/tsumiki`、`web/src/uv`、`internal/paint` の操作ごとのテスト
4. **つないで動かす**（ほぼ済み、2026-12-04。サブエージェントは使わず）：
   - 済み：実際の Claude Code に `.mcp.json` とプラグインでつなぎ、Claude にエンティティ、ブロック、アイテムを作らせた。ロックの流れ（強制解除、LOCK_LOST、LOCKED_BY_HUMAN、`lock_request`、「Claude に渡す」、元に戻す、別のセッションとの競合）を実際の Claude と画面で通した。保存した `.bbmodel` が Blockbench 5.2.4 で開けた。見つけた問題は直した（下の「つないで動かす段階で確かめたこと」）。
   - 残り：書き出した JSON をゲームで読めるかの確認（人の手が要る。Mod の開発環境で `runClient` などを使う）。マーケットプレイスからのプラグインの導入（`/plugin marketplace add nanaios/tsumiki`。リポジトリを公開してから）。
5. **見直し**：contract.md との食い違いを探して直します。
   - Go 側：範囲を絞って行います（たとえば、ロックと MCP ツールの5〜7節、WebSocket の11節）。2026-12-04 に2つのサブエージェントで全体を見始めましたが、使用量が多すぎたので途中で止めました（報告は得られていません）。
   - 画面側（UI）：延期します。UI の改良を予定しているので、改良のあとで見直します。
6. **UI の改良**（第1弾は済み、2026-12-05。サブエージェントは使わず）：
   - UI の設計の方法（Nielsen の10原則、重大度の評価、ダークテーマ、デザイントークン、WCAG 2.2、デジタル庁デザインシステム、Apple の HIG など）を調べ、内蔵ブラウザとヘッドレスの Chrome で今の画面を点検してから直しました。調べたこと、決まり、点検の結果は [ui-guidelines.md](ui-guidelines.md) にあります。
   - 直したこと：狭い幅でもパネルを割合で縮めて 3D ビューを残す。上のバーは狭いと文字を隠して折り返す。左右のパネルを別々に隠すボタン。描画モードでは右の列を広げ、UV パネルを大きくする（幅と境目をモードごとに覚える）。色、文字の大きさ、余白、部品の高さをデザイントークンにそろえ、コントラストの不足を直した。空のアウトライナーの案内。Claude の編集中の注意の重複を減らした。未保存の点。専用のアイコン（全体を表示、色の入れ替え、ブラシの大きさ、パネル）。
   - 確かめたこと：`svelte-check` はエラーも警告も0件、`vitest` は316件が通る（`layout.test.ts` を足した）。`npm run build` が通る。キツネ、木箱、ルビーのモデルを 640〜1280px の幅で撮り、パネルの切替、Ctrl+B、モードごとの幅、境目のキー操作、Claude の編集中の表示を確かめた。
   - 残したこと（ui-guidelines.md の表）：すぐ出るツールチップ、モデル一覧の行全体のクリック、`focus_selection` のボタン。
7. **仕上げ**（一部は済み、2026-12-05）：
   - 済み：`node scripts/notices.mjs` で `THIRD_PARTY_NOTICES.md` を作った（Go のモジュール11個、npm のパッケージ5個）。リリースのワークフローも、ビルドのたびに作り直します。
   - 済み：README（日本語と英語）と usage.md の「現状」を、プレリリースの内容に直した。
   - 残り：`usage.md` を実際の動きと照らし合わせます。
8. **リリース**（v0.1.0 をプレリリースとして公開、2026-12-05。ユーザーの指示）：
   - 手順：wip/implementation から main へのプルリクエストで CI（Ubuntu、Windows、macOS）を初めて通し、マージしてから、main に `v0.1.0` のタグを付けます。リリースのワークフロー（`.github/workflows/release.yml`）が6種類のバイナリを作って GitHub Release を公開するので、そのあとでプレリリースの印を付けます。
   - プレリリースにした理由：ゲームでの確認とマーケットプレイスからの導入が、まだだからです。配布したバイナリでこの2つを確かめ、問題がなければプレリリースの印を外します（`gh release edit v0.1.0 --prerelease=false --latest`）。直すところがあれば v0.1.1 などを出します。
   - v0.2.0（2026-12-07）：プラグインが tsumiki を自分で落とす形にして、グラデーション、カメラの追従、見え方タブなどと一緒に、プレリリースとして公開しました（下の14）。マーケットプレイスからの導入は確かめました。ゲームでの確認はまだです。
   - v0.2.1（2026-12-14）：ポートの取り合いの修正（nanaios/tsumiki#3）を、Latest のリリースとして公開しました（下の16）。
   - v0.3.0（2026-12-16）：チャットの中のビューア（MCP Apps、#9）と Claude Desktop の拡張機能（.mcpb、#7）を、Latest のリリースとして公開しました（下の19）。
9. **Claude の作業をカメラで追う**（済み、2026-12-06。ユーザーの依頼。サブエージェントは使わず）：
   - Claude が変えた場所へ 3D ビューのカメラが動く機能を、画面側だけで足しました（Go 側とやり取りの形は変えていません）。決まりと理由は [decisions.md](decisions.md) の「Claude の作業をカメラで追う」、取り決めは contract §14 にあります。
   - 書いたもの：`web/src/viewport/follow.ts`（どこを映し、どう動かすかを決める関数）と `follow.test.ts`（23件）。`controller.ts`（変更を集める、滑らかに動かす、陰の判定、人の操作で止める）、`camera.ts`（`view`、`lens`、`setView`）、`editor.svelte.ts`（`follow`、`followPaused`、`onClaudeChange`）、`types.ts`（`ClaudeChange`、`PaintedRect`、ViewCommand の `follow`）、`LockBand.svelte`（切り替えのボタンと「追従を再開」）、カメラのアイコン、文言。
   - 確かめたこと：`svelte-check` はエラーも警告も0件、`vitest` は339件が通る。`npm run build` が通る。一時フォルダのワークスペース（`TSUMIKI_HOME` も一時フォルダ）で、ビルドしたバイナリの常駐プロセスと MCP クライアント（Claude 役のスクリプト）を使い、内蔵ブラウザの実際の画面で次を確かめた：画面に収まる変更では動かない。画面外のしっぽでモデル全体を映す。小さな目には寄る。裏を向いた面を塗ると見える向きへ回る。頭の陰の鼻先を変えると前へ回る。ドラッグやホイールで止まり、止めている間は動かない。「追従を再開」で戻る。オフでは動かず、オンに戻すと最後の変更を映す。Claude のロックが終わると止めた状態が解ける。帯は 651px でラベルを残してボタンをアイコンだけにし、1280px では「カメラで追う」の文字も出る。Go のテストは、Go を変えていないので回していない。
   - 残したこと：Claude の `render` の角度にカメラを合わせる案（Go 側に新しいイベントが要る。2026-12-07 に実装した。12）。塗った面がほかのパーツに隠れている場合の扱い。実際の Claude（Claude Code）で試すこと。
10. **使用感のテストで見つかった課題**（2026-12-06。カメラの件は記録だけ。モデルの質は比べて、直す案の1〜3を実装した）：
   - テストの内容：ユーザーの依頼で、魔法 Mod 用の「魔術の祭壇」（ブロック）を、その場で Claude に作らせた。Claude（このセッションの Claude Code）が MCP のツールをスクリプトで呼び、17回の呼び出しで、形、テクスチャ（16×16 を4枚）、`render` での確認、保存と書き出しまで進めた。help は読んでいない。ユーザーは内蔵ブラウザで作業を見ていた。
   - **カメラは変更のたびに寄せる**：祭壇が1ブロックに収まり、最初の視点の中で作業が終わったので、カメラは一度も動かなかった（「画面に収まっていれば動かない」決まりのとおり）。ユーザーは、変更のたびにその場所へ寄るほうが好み。決めること：どこまで寄るか（変えたパーツが画面のどのくらいを占めるか、周りをどこまで入れるか）、向きを保つか、モデル全体に及ぶ大きな変更の扱い、変更が続けて来たときに揺れすぎないか、今の控えめな動きも設定で選べるようにするか。
   - **作ったモデルの質**：ユーザーは、以前 Blockbench 向けの非公式 MCP（[jasonjgardner/blockbench-mcp-plugin](https://github.com/jasonjgardner/blockbench-mcp-plugin)。Blockbench に MCP サーバーを足すプラグイン）を使ったときのほうが、出来上がりの質が高かったと感じた。Tsumiki の MCP の形が、Claude にとって使いやすくないのかもしれない。考えられる原因（比べた結果は下）：
     - ツールの形：6個の粗いツールに操作を JSON の配列で渡し、詳しい使い方は help で読む（[decisions.md](decisions.md) の「MCP の設計」）。使い方を探る手間がかかり、細かく試す回数が減るのかもしれない。
     - テクスチャの描き方：ピクセルを並べる操作（`pixels`、`rect`、`line`）が中心で、`paint_face` の陰影も単純。陰影やグラデーションを付ける手段や、解像度を上げたときの描き方が足りないのかもしれない。
     - 出来の確かめ方：`render` は 256px までで陰影も簡単なので、細かい出来を判断しにくいのかもしれない。
     - 作り方の手引き：help とスキルに、質を上げる手順（パーツの数、色の段階、陰影の付け方、確かめる回数）がない。
     - テストの条件：今回は Claude がスクリプト経由で、help を読まずに手早く作った。テストの進め方が質を下げた面もある。
   - 比べた（2026-12-06、ユーザーの依頼。サブエージェントは使わず）：同じ依頼（魔術の祭壇）を、Opus 5.5 のヘッドレスの Claude Code で、Tsumiki とプラグイン（Blockbench 5.2.4、プラグイン 1.10.1、`risky_eval` は外した）の両方に作らせた。プラグインのコードは読んでいない。結果と考察は [mcp-comparison.md](mcp-comparison.md)。
     - 出来：プラグイン側のほうが細部が多く（パーツ19対9、別のキューブの炎、金の柱）、平らな下地にくっきりした模様を描いていて、見た目がよかった。ただし、時間は約4倍（193秒対51秒）、料金は約6倍かかり、保存もされなかった。
     - 原因の見立て：ツールの数や描画の道具ではなさそう（プラグイン側も1pxの点と矩形で描いた）。help の workflow の「呼び出しを少なく」と「ノイズを少し」の勧め、256px の `render` を1回見ただけの確かめ方で、Claude が一度で作って見直さなかったことが大きい。
     - 直す案：手引きを「段階を分けて、見て直す」に変え、テクスチャの描き方の目安を書く。`render` を大きくし、複数の向きを1回で見られるようにする。edit に `shade` と `light_emission` を足す。直したあとでもう一度比べる。
   - 直した（2026-12-06、ユーザーの依頼で直す案の1〜3。サブエージェントは使わず）：中身は [mcp-comparison.md](mcp-comparison.md) の「直したこと」、理由は [decisions.md](decisions.md) の「作りの質：段階を分けて、見て直す」。
     - 手引き：help の workflow から「Keep calls few」を外して段階ごとに見て直す形にし、新しい話題 `quality`（形、テクスチャの描き方、確かめ方）を足した。instructions とスキルも合わせた。
     - render：最大 768px（既定 512px）。`view: "sheet"` で4方向を1枚に。`shade: false` は陰影なしで描く。
     - edit：ブロックとアイテムのキューブに `shade` と `light_emission`。`.bbmodel` の要素のキー（Cube.Extra）に入れ、`model.Cube` の `Shade`、`SetShade`、`LightEmission`、`SetLightEmission` で読み書きする（書き出しも同じものを使うようにした）。
     - 確かめたこと：`go vet`、`go test -race`（12のパッケージ、e2e を含む）が通る。ビルドしたバイナリを MCP クライアントで動かし、画像と書き出しを確かめた。画面側は変えていないので、`svelte-check` と `vitest` は回していない。
     - contract（§2、§3、§7）と spec を直した。
   - 比べ直した（2026-12-06、ユーザーの依頼で直す案の4）：直したあとの Tsumiki（コミット前のコード）に、同じ依頼を同じ条件（Opus 5.5）で作らせた。結果は [mcp-comparison.md](mcp-comparison.md) の「直したあとの比較」。
     - 出来：パーツ17（直す前は9、プラグインは19）。土台の段、柱頭、張り出した金の縁、浮いた水晶と上下の先、別のキューブの炎（`shade: false`、`light_emission` 14）が加わり、テクスチャも平らな下地にくっきりした模様になった。プラグインの結果に近づいた。
     - かかったもの：92秒、18回の呼び出し、エラー0、料金の目安 0.44ドル（直す前の約1.8倍、プラグインの約1/3）。
     - 効いたのは主に help の `quality`。sheet は2回見たが、見たあとで直すことはなかった。見て直す流れを強める手引きの案はある（まだ決めていない）。
11. **シンプルなグラデーション**（検討と実装は済み、2026-12-07。ユーザーの依頼。サブエージェントは使わず）：
   - いきさつ：先に「テクスチャの描き方を増やす」案（グラデーションの段とディザ、重ね方、丸石・木材・金属などの質感のひな形、エディタの試し塗り）を検討した（2026-12-06〜07、コミット 80315e9）。ユーザーが、質感まわりは好みではないと分かったので、その検討は破棄し（文書、画像、試作を消した）、代わりにシンプルなグラデーションを検討した。中身と見本は [gradient-study.md](gradient-study.md)。
   - 案：Claude は `paint_face` と `rect` の `color` に色の並び（2〜16色）を渡し、向きを `angle`（CSS と同じ数え方）で決める。エディタは描画の道具に「グラデーション」を足す（塗りつぶしと同じ範囲に、ドラッグでメインの色からサブの色へ。結果は `pixels` の操作で送る）。書き込みは置き換えのまま。重ね方、レイヤー、段、放射は入れない。
   - 見本の画像（`doc/images/gradient-*.png`）は、使い捨ての試作（HTML と JavaScript）とヘッドレスの Chrome で作った。試作は残していない。
   - 実装（2026-12-07、ユーザーの依頼「資料を参考に実装して」）：「まだ決めていないこと」はどれも案のとおり（decisions.md）。Go は `internal/paint/gradient.go`（色の並びと `angle` の読み取り、計算、混ぜ方）と `rect`、`paint_face` の対応、テスト `gradient_test.go`。help は `texture`、`texture.ops`、`quality` と、プラグインのスキルを更新。画面は `web/src/lib/paint.ts`（`Stroke` の道具 `gradient`、`mixRGBA`、`gradientT`）、道具の型、上のバーと UV パネルのボタン、アイコン、文言（日本語と英語）、テスト。資料は contract §4 と §14、spec、usage、decisions。
   - 確かめたこと：`go build ./...`、`go vet ./internal/paint/`、`gofmt`、全体の `go test ./...`（e2e を含む。`-race` なし）、全体の `vitest`（346 件）、`svelte-check`（0 エラー）。使用量の都合で、`go test -race ./...` と実際の Claude での確認はまだ。
   - 画面での確認（2026-12-07、ユーザーの依頼「画面で確かめる」）：使い捨てのワークスペース（`TSUMIKI_HOME` はセッションの作業フォルダ）で `tsumiki serve`（`TSUMIKI_DEV_ORIGINS=http://localhost:5173`）と Vite の開発サーバーを起動し、内蔵ブラウザで確かめた。ブロック1つと、白い四角と縁と Claude の `rect` のグラデーション（`angle` 90）を描いたテクスチャを、小さな MCP クライアントで用意した。道具のボタンは上のバーと UV パネルの両方に出て、上のバーのツールチップはキーなしの「グラデーション」。UV パネルでのドラッグは、起点と同じ色の範囲だけを黒から白へ塗り、サーバーの `read_region` で値（8行で #000000、#242424 … #ffffff）と、履歴の「t1 にグラデーションを描画」1件を確かめた。3D ビューでのドラッグも、面の向きどおりに茶色の範囲だけを塗った。取り消しも効いた。ブラウザの道具のドラッグは Shift を送れず、右ボタンのドラッグもできないので、Shift（水平にそろう）、右ボタン（サブの色からメインの色へ）、動かさずに離す（履歴が増えない）、ドラッグ中の Esc（何も変わらない）は、UV パネルにポインターのイベントを JavaScript で送って確かめた。
   - 使い方の見本（2026-12-07、ユーザーの依頼）：同じ使い捨てのワークスペースで、このセッションが MCP ツールを直接呼んで、「近未来的な機械」（グラデーションを使う）と「中世の木製工作台」（ノイズを使う）のブロックを作った。テストの成果物として [samples/](samples/) に残した（モデル、テクスチャ、送った操作、render の画像、作って分かったこと）。
   - 次：実際の Claude に頼んで塗ってもらう確認。`go test -race ./...` は、12 の確認のときに全体で回して通った（2026-12-07）。
12. **Claude の render の角度にカメラを合わせる**（済み、2026-12-07。ユーザーの依頼。サブエージェントは使わず）：
   - Claude が `render` でモデルを確かめると、エディタの 3D ビューのカメラが同じ角度へ回り、モデル全体を映します（`sheet` は最初の iso の角度。`show: "uv"` では動かない）。「カメラで追う」の続きで、動くのは Claude がロックを持っている間だけです。切り替え、一時停止、「追従を再開」も同じものを使います。決まりと理由は [decisions.md](decisions.md) の「Claude の render の角度にカメラを合わせる」、取り決めは contract §7、§11、§14 にあります。
   - 書いたもの：Go は `render.Camera`（角度の計算）、`core.EventRender` と `core.RenderView`、`Document.Rendered`、MCP の `render` からの呼び出し、WebSocket の `render` メッセージ。画面は `types.ts`（`RenderMessage`、`ClaudeChange` の `render`）、`editor.svelte.ts`、`follow.ts`（`renderDirection`、`planRender`、`screenUp`）、`controller.ts`（`onClaudeRender`、`showRender`、`glideTo`。「追従を再開」は、最後の変更か render のうち新しいほうを映す）、ツールチップの文言（日本語と英語）。テストは render、core、mcpserver、server と `follow.test.ts`（3件。画面の右と上が Go の render のカメラと揃うことを、名前のある向きと明示した角度で確かめる）。
   - 確かめたこと：`go vet ./...`、`go test -race ./...`（12のパッケージ、e2e を含む）、`vitest`（349件）、`svelte-check`（エラーも警告も0件）が通る。使い捨てのワークスペース（`TSUMIKI_HOME` はセッションの作業フォルダ）で、ビルドしたバイナリの `tsumiki serve`（`TSUMIKI_DEV_ORIGINS=http://localhost:5173`）と Vite の開発サーバーを動かし、Claude 役の小さな MCP クライアント（いつも同じ `Tsumiki-Connection` を使う）で、向きの分かるブロックを作った。内蔵ブラウザで次を確かめた：front、top（北が上）、sheet（iso）で、Claude の画像と同じ向きになる。手でカメラを動かして止めている間の render では動かず、「追従を再開」で最後の render（front）を映す。編集の直後に render が来ると、render の向き（back）で終わる。Claude がロックを返したあとの render では動かない。コンソールのエラーはなかった。
   - 残したこと：実際の Claude（Claude Code）で試すこと。`render` の `highlight` を画面で使うこと。
13. **見え方（display）のタブ**（済み、2026-12-07。ユーザーの依頼「Blockbench みたいに、編集、描画の次のタブを作って」。サブエージェントは使わず）：
   - ブロックとアイテムで、アイテムとしての見え方（モデル JSON の `display`）を、上のバーの「見え方」タブで設定できるようにしました。場所は9つ（三人称と一人称の右手・左手、頭、インベントリ、地面、額縁、棚）。3D ビューは選んだ場所でゲームが描く位置にモデルを置き、単色の箱のプレイヤー、額縁、インベントリのマス、地面、棚板を添えます。Claude も新しい操作 `set_display` と `set_model` の `gui_light` で同じ設定ができます。決まりと理由は [decisions.md](decisions.md) の「見え方（display）のタブ」、取り決めは contract §2、§3、§7、§10、§14 にあります。
   - 書いたもの：Go は `internal/model/display.go`（`Display`、`SetDisplay`、`FrontGUILight`、`ParentModel`。値は `.bbmodel` の `display` と `front_gui_light` のまま）と Doc の `display`、`parent_model`、`gui_light`、`internal/ops/display.go`（`set_display`）と `set_model` の `gui_light`、書き出しの `gui_light`、query の outline の `display:` の行、help の新しい話題 `display` と edit.ops、kinds、editor、プラグインのスキル。画面は `lib/display.ts`（ゲームと同じ値の決め方、Minecraft の親モデルの値、プリセット）、`components/DisplayPanel.svelte`、`viewport/displayscene.ts`（場所ごとの置き方、カメラ、添える形）、`controller.ts`（タブの出入り、固定の視点、このタブでは選択や追従をしない）、`camera.ts`（視野の変更、平行投影への切り替え、固定）、`stage.ts`（グリッドを隠す）、上のバー、ショートカット（このタブには道具のキーがない）、文言（日本語と英語）。テストは Go の model、ops、export、mcpserver と、`display.test.ts`、`displayscene.test.ts`（16件）。
   - 確かめたこと：`go vet ./...`、`go test -race ./...`（12のパッケージ、e2e を含む）、`vitest`（365件）、`svelte-check`（エラーも警告も0件）が通る。使い捨てのワークスペースで、ビルドしたバイナリの `tsumiki serve` と Vite の開発サーバーを動かし、Claude 役の MCP クライアントでキューブの剣（アイテム）を作って、画面を確かめた。内蔵ブラウザのペインがほかのタブの後ろにあったので、画面はヘッドレスの Chrome（DevTools プロトコル）で操作して撮った。確かめたこと：「見え方」タブで、親（`minecraft:block/block`）の値と、その出どころが出る。三人称、インベントリ、一人称、頭、額縁、地面のプレビューが、ゲームの置き方どおりになる。「道具」のプリセットが棚以外に書き込まれ、点が付く。数字を1つ変えると、その場所の3つの値がまとめて書かれる（三人称・右手の回転 Z を 10 にすると、剣が前へ少し上向きに出る）。「設定を消す」、GUI の光、元に戻す・やり直しが効く。Claude の `set_display` がその場でパネルとプレビューに出て、Claude の編集中は読み取り専用になる。編集タブに戻ると、元のカメラ、グリッド、パネルに戻る。エンティティではタブが押せず、理由がツールチップに出る。保存した `.bbmodel` に `display` と `front_gui_light` が入る。書き出しは、このワークスペースに Mod の ID がなかったので画面では確かめず、Go のテストに任せた。
   - 残したこと：実際の Claude（Claude Code）とゲームでの確認。インベントリの光（正面から）をプレビューの陰影に出すこと。棚の正確な置き方。3D ビューのハンドルで値を動かすこと。親モデル（`parent`）を画面で変えること（キューブのモデルに `item/generated` を親にすると要素が描かれないため、今回はプリセットで値を書き込む形にした）。
14. **プラグインを配りやすくする**（済み、2026-12-07。ユーザーの依頼「プラグイン化を進めて、配布しやすい形にして」。サブエージェントは使わず。Claude Code の説明書を読むためにだけ web-fetch を1回使った）：
   - プラグインだけで使い始められるようにしました。プラグインの起動役（`bin/tsumiki`、`bin/tsumiki.cmd`、`scripts/install.ps1`）が、プラグインと同じ版の tsumiki を GitHub Releases から落として `checksums.txt` で確かめ、`~/.tsumiki/bin/<版>/` に置いてから動かします。`.mcp.json` のコマンドは `${CLAUDE_PLUGIN_ROOT}/bin/tsumiki`。プラグインの `bin/` は Claude のシェルの PATH にも入るので、Claude が `tsumiki init` を実行できます。決まりと理由は [decisions.md](decisions.md) の「プラグインが tsumiki を落とす」。
   - 書いたもの：起動役の3つのファイル、`plugin.json`（説明、`documentationUrl`、`supportUrl`、`network.hosts`）、`marketplace.json`（版を消し、`category` と `tags` を足した）、スキルの「Before you start」、リリースのワークフロー（タグとプラグインの版を比べる）、テスト `cmd/tsumiki/plugin_test.go`（マニフェストの形、改行、実行権限、それに手元の仮のリリースを相手に、初回のダウンロード、2回目、`TSUMIKI_BIN`、チェックサムの不一致、つながらないとき。Windows では `tsumiki.cmd` と Git Bash の両方）。資料は README（英語と日本語）、usage、spec、decisions。
   - 確かめたこと（この PC、Windows、Claude Code 2.1.335）：`claude plugin validate --strict` がマーケットプレイスとプラグインの両方で通る（プラグインのディレクトリ向けの、アイコンがないという警告だけ）。本物の v0.1.0 のリリースを相手に、`tsumiki.cmd` が初回 2.5 秒で落として確かめ、2回目は 80 ミリ秒で動く。Git Bash からも動く。Claude Code が `--plugin-dir`（パスに空白を含む場所に写したもの）でこの起動役から MCP サーバーを起動し、落としてつながった。`CLAUDE_CONFIG_DIR` を使い捨てのフォルダにして、手元の複製を `claude plugin marketplace add` と `claude plugin install tsumiki@tsumiki` で入れ、MCP サーバーがつながった。Haiku の Claude に頼むと、Claude のシェルで `tsumiki` がプラグインの起動役を指し、`tsumiki version` が動いた。`go test -race ./cmd/tsumiki` の新しいテストが通る。macOS と Linux の sh の起動役は、この PC では動かせないので、CI の Go のテスト（Ubuntu と macOS）で確かめる。
   - コミット `17a91f0` を push し、main へのプルリクエスト nanaios/tsumiki#2（v0.1.0 以降の11件のコミットをまとめたもの）を出した（ユーザーの指示「push や PR まで、すべてやって」）。push したあと、`CLAUDE_CONFIG_DIR` を使い捨てのフォルダにして `claude plugin marketplace add nanaios/tsumiki#wip/implementation` と `claude plugin install tsumiki@tsumiki` を実行し、GitHub から入れたプラグインの起動役が v0.1.0 のリリースを落として MCP サーバーがつながることを確かめた。
   - 版を 0.2.0 に上げた（ユーザーの指示）。プルリクエストをマージしたら、すぐに main にタグ `v0.2.0` を push する。プレリリースの印を付けるかは、v0.1.0 と同じくユーザーに確かめる。
   - CI で見つかったこと：最初の push の CI で、v0.1.0 からある `internal/server` の `TestWebSocketListAndCreate` が Ubuntu で1回失敗した。モデル一覧は裏の goroutine から送られるので、`create` の返事より先に届くことがあり、テストはそれを読み捨てて来ない一覧を待っていた。テストを直した（`4acf3a2`。返事の前のメッセージも見る）。
   - マージとリリース（2026-12-07、ユーザーの指示「全部やって。マージもして」）：CI がすべて通ってから、nanaios/tsumiki#2 をマージコミットでマージした（main = `52a6439`。wip/implementation は残した）。main に注釈付きのタグ `v0.2.0`（「Tsumiki v0.2.0 (pre-release)」）を付けて push した。リリースのワークフローは、版の確かめは通ったが、テストの `TestEndToEnd` が1回失敗した（`tsumiki stop` のすぐあとに中継役が常駐プロセスを起動し直したところで、新しい常駐プロセスが起動中に終わった）。v0.1.0 から関係するコードは変わっておらず、それまでの実行ではいつも通っていたので、まれに起きる失敗と見て、同じコミットのまま失敗したジョブだけを実行し直し、通った。6種類のバイナリと `checksums.txt` が公開され、v0.1.0 と同じくプレリリースの印を付けた（`gh release edit v0.2.0 --prerelease --latest=false`。ゲームでの確認がまだのため）。
   - 公開したあとの確認：`CLAUDE_CONFIG_DIR` を使い捨てのフォルダにして、利用者と同じ `claude plugin marketplace add nanaios/tsumiki`（main）と `claude plugin install tsumiki@tsumiki` で入れた。キャッシュに 0.2.0 のプラグインが入り、起動役が v0.2.0 のリリースを落として MCP サーバーがつながり、`tsumiki version` は 0.2.0 だった。
   - `TestEndToEnd` の失敗の原因と修正（2026-12-07、ユーザーの指示「進めて」）：`go test ./...` はパッケージを並行して動かし、`internal/relay` のテストは、自分の使い捨てのレジストリが選んだ 47300 番台のポートで仮の常駐プロセスを立てる。e2e の常駐プロセスを止めて起動し直す間にそのポートを取られると、新しい常駐プロセスはポートを使えずに終わる。中継役は起動する前のポートしか確かめていなかったので、INTERNAL を返していた。実際の使い方でもまれに起こりうる。直したこと：起動した常駐プロセスが起動中に終わり、ポートがふさがっていれば、もう一度そのポートに聞き（同じワークスペースの常駐プロセスが答えればそれを使う）、そうでなければ `workspace.Reallocate` で別のポートへ移して1回だけ起動し直す（`internal/relay/daemon.go`。起動の部分をテストで差し替えられるよう `spawnServe` にした）。テスト `TestEnsureDaemonPortTakenAtStart`（起動の間に取られたら移ってつながる。移った先も取られていたら、やり直しは1回だけでエラーを返す）。直す前の形で、このテストが CI と同じエラーで失敗することも確かめた。e2e テストは、失敗したときに `daemon.log` の終わりを出すようにした。資料は contract（EnsureDaemon）、decisions（常駐プロセスの終わり方）、usage（困ったとき）。確かめたこと：`go vet ./...`、`go test -race ./...`、それに `go test -count=4 ./cmd/tsumiki ./internal/relay ./internal/workspace`（ポートを使う3つのパッケージを並行して4回）が通る。「ポートが空いたまま終わったら起動し直さない」というテストも書いたが、ほかのパッケージのテストがそのポートを取ることがあって安定しなかったので、「やり直しは1回だけ」のテストに替えた。
   - 残したこと：macOS と Linux で実際に動かすこと（CI のテストのほかに）。プラグインのアイコン（ユーザーが決める）。チームで使うときの `.claude/settings.json`（`extraKnownMarketplaces` と `enabledPlugins`）の案内は、動きを確かめていないので書いていない。上の `TestEndToEnd` の失敗を直すこと。
   - 次の版を出すとき：`plugin.json` の版を上げて main にマージし、すぐにタグ `v<版>` を push する。main に入ってからリリースができるまでの数分は、新しい版のプラグインを入れた人の起動役がリリースを見つけられない。
15. **リリースの形を整える**（済み、2026-12-10。ユーザーの依頼「タグだけしか表示されてなくて、一般的な奴から外れてない？ファイルとかが表記されるいつもの奴にして」。サブエージェントは使わず）：
   - 先に、nanaios/tsumiki#3（ポートの取り合いの修正）をマージした（ユーザーの指示「マージして」。main = `2751e8d`）。ユーザーは、push やマージのたびに確かめなくてよいと言った。
   - 原因：v0.1.0 も v0.2.0 もプレリリースだったので、Latest のリリースがなかった。リポジトリの表のページの Releases 欄にはタグの数しか出ず、リリースのページでもファイルの一覧（Assets）がたたまれていた。リリースノートは GitHub が自動で作る2行だけだった。
   - 直したこと：`CHANGELOG.md`（Keep a Changelog の形、英語。0.1.0、0.2.0、Unreleased に #3）、`scripts/release-notes.mjs`（その版の節に、入れ方、OS ごとのファイルの表、チェックサムの確かめ方を添えて出す。節がなければ失敗する）、リリースのワークフロー（ノートを最初に作り、`--notes-file` と `--generate-notes` で出す。後ろに付いた版だけ `--prerelease`）。資料は README（英語と日本語。現状の欄と、リリースの手順）、usage、decisions（「リリースの形」）。
   - 公開済みのリリース：v0.2.0 のノートを新しい形に書き直し（GitHub が作った「What's Changed」はそのまま後ろに残した）、プレリリースの印を外して Latest にした。v0.1.0 もノートだけ書き直し、プレリリースのまま残した。内蔵ブラウザで、表のページの Releases 欄に「Tsumiki v0.2.0 Latest」が出ること、リリースのページでノートとファイルの一覧（名前、大きさ、SHA-256）が開いて出ることを確かめた。
   - 確かめていないこと：新しいワークフローで実際にリリースを出すこと（次の版のタグのとき。v0.2.1 で確かめた。16）。手元では、ノートの出力、節がないときの失敗、プレリリースの切り替えの bash の部分を確かめた。YAML の文法は目で確かめた（手元に YAML のパーサーがなかった）。
16. **v0.2.1 のリリース**（済み、2026-12-14。ユーザーの依頼「それやっといて」。サブエージェントは使わず）：
   - 中身：nanaios/tsumiki#3（常駐プロセスの起動中にポートを取られたら、別のポートへ移して起動し直す）だけです。CHANGELOG の Unreleased にあった #3 の節を、そのまま `[0.2.1] - 2026-12-14` にしました。
   - 手順：クラウドのセッション（claude.ai のプロジェクト）で、wip/implementation（`a89bada`）から作ったブランチ `claude/project-thread-jzqw5n` に、版を 0.2.1 に上げるコミット `634767e`（`plugin.json`、CHANGELOG、README と usage の現状の欄）を積み、main へのプルリクエスト nanaios/tsumiki#5 を出した。CI（Ubuntu、Windows、macOS、Web）が通ってから、マージコミットでマージした（main = `64d1992`）。main の CI も通ってから、注釈付きのタグ `v0.2.1`（「Tsumiki v0.2.1」）を付けて push した。公開の前に、ユーザーに「ok」をもらった。
   - タグの push：クラウドのセッションからは、タグの git push も、GitHub の API でタグを作ること（`git/tags`）も拒まれた。そこで、ユーザーの PC の手元の複製（`C:\Users\nanai\Programs\tsumiki`）から Remote Control で push した。PC で変わったのは `git fetch` とタグだけで、作業ツリーと wip/implementation はそのまま。
   - 結果：新しい形のリリースのワークフローの初めての実行は、版の確かめ、ノートの作成、テストを含めて1回で通った。「Tsumiki v0.2.1」が Latest になり、ノートは CHANGELOG の 0.2.1 の節、入れ方、ファイルの表、GitHub の「What's Changed」（#3、#4、#5）の順に出た。6種類のバイナリと `checksums.txt` が付いた。クラウドで Linux（amd64）のファイルを落とし、`checksums.txt` と合うことと、`tsumiki version` が `tsumiki 0.2.1` を返すことを確かめた。
   - 確かめていないこと：v0.2.1 のプラグインをマーケットプレイスから入れて動かすこと。ゲームでの確認（変わらず）。
17. **Claude Desktop の拡張機能（.mcpb）**（済み、2026-12-14。ユーザーの依頼「.mcpb にするワークフローとか組める？」。サブエージェントは使わず）：
   - リリースごとに、OS と CPU ごとの `.mcpb`（MCP Bundle、manifest 0.3）を6つ作り、リリースに添付する。拡張機能の設定で Mod のフォルダ（`user_config.workspace`、directory 型、必須）を選ぶと、その値が `TSUMIKI_WORKSPACE` として `tsumiki mcp` に渡る。中身はリリースのファイルの `tsumiki` そのもの（落とさない）。
   - 書いたもの：`mcpb/manifest.json`（ひな形）と `mcpb/README.md`、`scripts/mcpb.mjs`（`pack` と、Claude Desktop と同じ起動のしかたで確かめる `check`）、ワークフロー `.github/workflows/mcpb.yml`（Desktop extensions）、テスト `cmd/tsumiki/mcpb_test.go`（manifest の tools が `mcpserver.Tools()` と同じか）、リリースノートの「Claude Desktop」とファイルの表の列、README（英語と日本語）、CHANGELOG の Unreleased。
   - ワークフローの形：release.yml は変えず、別のワークフローにした。Release の実行が成功したあと（`workflow_run`。タグは `head_branch` に入る）にリリースのファイルを落とし、`checksums.txt` で確かめてから6つを作り、Linux、Windows（x64）、macOS（Apple シリコン）で起動を確かめてから添付する。手で（`workflow_dispatch`、タグを入れる）既存のリリースにも足せる。PR では最新のリリースのファイルで作って確かめ、成果物 `mcpb` に置くだけ。`.mcpb` は `checksums.txt` に入れない（リリースの途中で書き換えると、プラグインの起動役が読むのとぶつかるため。GitHub が各ファイルの SHA-256 を出す）。
   - 確かめたこと（クラウド）：v0.2.0 のリリースのファイルで6つを作り、Windows 版の manifest と、`server/tsumiki` の実行権限が zip に残ることを見た。Linux 版を `check` で起動し、空白を含む Mod のフォルダで、`tsumiki version`、ツール6つ、`model list` が通り、常駐プロセスが止まることを確かめた。`actionlint`、`go vet ./cmd/tsumiki`、`TestMCPBManifest`（説明を1文字変えると失敗することも）。
   - PR と CI（nanaios/tsumiki#7）：PR の実行では v0.2.1 のファイルで6つを作り、Linux、Windows（x64）、macOS（Apple シリコン）で `check` が通った。最初の実行では Windows だけ、確かめは通ったあとの後片付けで EBUSY になった（サーバーの入力を閉じる前に、同期の削除が走っていた）。サーバーが終わるのを待ってから消すように直した（`0282f2d`）。ユーザーの選択（「マージして v0.2.1 にも付ける」）で main にマージし（`ea7afd7`）、ワークフローを手で実行して v0.2.1 のリリースに6つの `.mcpb` を付けた。
   - クラウドのセッションからは、リリースのノートを書き換えられない（API が 403）。v0.2.1 のノートのファイルの表には `.mcpb` の列がない（ファイル自体は Assets にある）。次の版からはノートにも出る。
   - 確かめていないこと：実際の Claude Desktop で入れて使うこと。macOS で Claude Desktop が展開したファイルに quarantine が付くか。
   - 残したこと：Claude Desktop だけの人は `tsumiki init` を実行しにくい（拡張機能の中の `tsumiki` はシェルの PATH にない）。アイコン（ユーザーが決める）。
18. **チャットの中のビューア（MCP Apps）**（済み、2026-12-15。ユーザーの依頼「MCP Apps という便利な機能があるらしい。調べて、実装できそうなら実装して PR を出して」。サブエージェントは使わず）：
   - MCP Apps（MCP の拡張 `io.modelcontextprotocol/ui`、仕様 2026-01-26）に対応した。Claude Desktop などの対応したアプリでは、`render` の結果がマウスで回せる 3D のビューとしてチャットに出る。会話でいちばん新しいビューは、アプリ専用のツール `viewer` でモデルを読み直して Claude の変更を映し、古いビューはその `render` の画像を出す。Claude Code などの描かないアプリには、ツール6つと結果が今までと同じに見える。決まりと理由は [decisions.md](decisions.md) の「チャットの中のビューア」、取り決めは contract §7.1。
   - 書いたもの：Go は `internal/mcpserver/apps.go`（リソース、`viewer` ツール、拡張を宣言しないクライアントから隠す門、`render` の `structuredContent`）、`Document.Generation`、`webui.Viewer`、中継役（`AppTools` と門、常駐プロセスへは拡張を宣言）。テストは `apps_test.go` と `relay_test.go` の `TestAppsThroughTheRelay`。画面は `web/src/viewer/`（`bridge.ts` はホストとのやり取り、`state.ts` は結果の読み取りと、どのビューを生かすかの選び方と間隔、`scene.ts` はエディタの 3D の部品を使う描画、`main.ts`、`strings.ts`、`viewer.css`）、`web/viewer.html`、`web/vite.viewer.config.ts`（1つの HTML にまとめる）、テスト `bridge.test.ts`、`state.test.ts`。`npm run build` が `viewer.html` も作る。
   - 確かめたこと：`go vet ./...`、`go test -race ./...`（e2e を含む）、`vitest`（384件）、`svelte-check`（エラーも警告も0件）が通る。公式の SDK（`@modelcontextprotocol/ext-apps` 2.0.4）のホスト側（AppBridge）を使い捨てのページに置き、ヘッドレスの Chromium で、ビルドしたバイナリの中継役（`tsumiki mcp`）とつないで確かめた：拡張を宣言するとツールが7つ、`render` と `viewer` の `_meta`、リソースの MIME が正しい。ビューがライブになり、`render` をし直さなくても塗った変更が映る。2つ目の `render` のビューがライブになり、1つ目は「このときの画像」に変わる。エディタを開く（`http://127.0.0.1:<ポート>/?model=...`）、全画面の求めがホストに届く。高さの知らせが届く。既定の CSP で違反もコンソールのエラーもない。
   - 確かめていないこと：実際の Claude Desktop での表示と動き（クラウドのセッションからは動かせない）。Claude Desktop の拡張機能（.mcpb）からの表示。
   - サイドパネル（同じ日、ユーザーの依頼「サイドにあるほうが見やすい」）：リソースに `preferredDisplayMode: "fullscreen"` を付け、Claude では `render` のたびにビューが会話の横のサイドパネルに開くようにした。ボタンは「広げる」と「会話に戻す」。幅 480px より狭いときは、状態とボタンをそれぞれ1行にする。同じホスト役で、幅 340px のパネルを再現して確かめた（広げる、ドラッグとホイール、3つ目の `render` でパネルのビューが「このときの画像」になり「会話に戻す」が残る、戻すと inline）。サイドパネルが使えるのは、チャットと Cowork が一つになった画面の会話だけ（Claude の説明書）。実物ではまだ確かめていない。
   - 残したこと：ビューの単色表示の色は Go の `render` と少し違う（エディタの単色表示と同じ）。ビューで `highlight` を使うこと。
19. **v0.3.0 のリリース**（済み、2026-12-16。ユーザーの依頼「releaseしといて」。サブエージェントは使わず）：
   - 中身：チャットの中のビューア（MCP Apps、nanaios/tsumiki#9）と、Claude Desktop の拡張機能のワークフロー（.mcpb、#7）。どちらも機能を足すものなので、0.2.2 ではなく 0.3.0 にした。CHANGELOG の Unreleased を `[0.3.0] - 2026-12-16` にし、「Known limitations」（実際の Claude Desktop ではビューも拡張機能もまだ試していないこと、ゲームでの確認）を足した。README（英語と日本語）と usage の現状の欄も 0.3.0 にし、まだ確かめていないことに実際の Claude Desktop での確認を足した。
   - 手順：クラウドのセッションで、main（`13ec5ce`）から作ったブランチ `claude/project-thread-2pte11` に、wip/implementation（`68ebfb1`、v0.2.1 の申し送りの2行の直し）をマージし、版を 0.3.0 に上げるコミット `13483c3` を積んで、main へのプルリクエスト #10 を出した。CI（Ubuntu、Windows、macOS、Web）が通ってから、マージコミットでマージした（main = `3adaaf1`）。マージは自動モードに止められたので、ユーザーに決定のカードで確かめた（「マージして v0.3.0 を公開」を選んだ）。main の CI も通ってから、ユーザーの PC の手元の複製から Remote Control で、注釈付きのタグ `v0.3.0`（「Tsumiki v0.3.0」）を `3adaaf1` に付けて push した。PC で変わったのは、タグと `origin/main` だけで、wip/implementation と作業ツリーはそのまま。
   - 結果：Release と Desktop extensions のワークフローがどちらも1回で通った。「Tsumiki v0.3.0」が Latest になり、6種類のバイナリ、`checksums.txt`、6つの `.mcpb` の計13個が付いた。ノートのファイルの表に `.mcpb` の列が出た最初のリリース。クラウドで Linux（amd64）のファイルと `.mcpb` を落とし、`checksums.txt` と合うこと、どちらの `tsumiki version` も `tsumiki 0.3.0` を返すこと、`.mcpb` の manifest の版が 0.3.0 であることを確かめた。
   - 確かめていないこと：実際の Claude Desktop でのビューと拡張機能。v0.3.0 のプラグインをマーケットプレイスから入れて動かすこと。ゲームでの確認（変わらず）。

## 第5組で確かめたこと

一時的な起動用プログラム（core、mcpserver、server、ビルドした画面をつないだもの。確認後に削除）で、内蔵ブラウザの実際の画面と MCP クライアントを使って、次を確かめました。

- モデル一覧のページが WebSocket でつながり、Claude がモデルを作ると一覧がその場で更新される。
- エディタ画面にスナップショットが届き、アウトライナーと 3D ビューに出る。Claude の編集とテクスチャがその場で反映され、変更したパーツがオレンジに光る。ロックの帯に Claude のラベルと残り秒数が出る。
- 人間が強制解除してドラッグで動かすと、Claude の次の呼び出しに LOCK_LOST と変更の要約が1回だけ返る。
- Claude の `lock_request` が帯と通知に出て、「Claude に渡す」でロックが空き、Claude が続けて編集、保存できる。

## 第6組で確かめたこと

画面を埋め込んで作ったバイナリと一時的なテスト（MCP でエンティティとブロックのモデルを作るもの。確認後に削除）で、内蔵ブラウザの実際の画面を使って、次を確かめました。

- `tsumiki open` が常駐プロセスを裏で起動し（約0.15秒）、`status` が版を示し、`stop` が保存して止める。
- Claude のロックが切れるまでは UV パネルの描画と編集が止まり、「Claude が編集中のため描けません」と出る。
- 描画モード：ペン、直線、矩形（枠と塗り）、塗りつぶし、スポイト、パレットの色の選択と追加。どれも1回の操作が1つの履歴になり、ラベル（例：「t1 に直線を描画」）が付く。最初の描画でロックが人間に移る。
- テクスチャの作成（名前の検査、作ったテクスチャへの切り替え）とサイズ変更（拡大縮小）。UV の大きさと画像の大きさが違うと、枠と「UV 64×64」が出る。エンティティで2枚目のテクスチャを選ぶと、使われない旨が出る。
- 編集モード：Box UV のキューブをドラッグすると、整数単位で `uv_offset` が変わる（「c2 の UV を移動」）。ブロックでは面の角をドラッグして UV の大きさを変え、面の回転とテクスチャの割り当てを変えられ、元に戻すで戻る。
- ホイールでの拡大縮小、「全体を表示」、ピクセルの座標の表示。テクスチャのないモデルでは「+ テクスチャ」の案内が出る。コンソールのエラーはなかった。

## つないで動かす段階で確かめたこと

Claude デスクトップアプリに入っている Claude Code（claude.exe 2.1.335）を CLI として使いました（ユーザーに `auth login` してもらった）。一時フォルダのテスト用 Mod（`tsumiki init --mcp-json` 済み）で、Claude（Sonnet 5.5）を `-p` で動かし、許可したのは Tsumiki のツールだけです。画面は内蔵ブラウザで見ました。

- `.mcp.json`：`-p` では承認なしで読み込まれ（`source: project`）、6つのツールが見えた。`claude mcp get` も設定を正しく読んだ。
- エンティティ（キツネ）：help（workflow、edit.ops、texture.ops、uv、coords）を読んでから、形とテクスチャをそれぞれ1回の呼び出しで作り、render で3方向を見て直してから保存した。46秒かかり、ツールのエラーはなかった。モデル一覧とエディタにもその場で出た。
- ブロック（木箱）：側面と上下面で別のテクスチャを描き、保存して JSON を書き出した（ブロックモデル、blockstate、items、アイテムモデル）。31秒で、エラーなし。
- プラグイン（`--plugin-dir plugins/tsumiki`）：Claude は最初にスキル `tsumiki:tsumiki` を読み込み、プラグインの MCP サーバーにつながった。ワークスペースのない Mod では NO_WORKSPACE を受けて、ユーザーに `tsumiki init` を頼んだ。init のあとは、アイテム（ルビー）を作って書き出した。`claude plugin validate` も通った（アイコンがないという警告だけ）。
- ロック：
  - Claude の作業中に画面で強制解除すると、次の呼び出しが LOCK_LOST になった。Claude は取り返そうとせず、`lock_request` を送って待った。
  - 「Claude に渡す」で空けて続きを頼むと、`model info` の履歴で人間の変更（c15 を非表示）に気づき、意図を確かめてきた。
  - 人間の編集中に頼むと、LOCKED_BY_HUMAN を受けて `lock_request` を送り、渡したあとで編集した。
  - 人間が Claude の変更を元に戻すと、`model info` の「Undo: …」と read_region で確かめた。
  - 2つのセッションで同時に編集すると、後から来た側は LOCKED_BY_OTHER_CLAUDE を受け、奪わずにユーザーに知らせた。
- 画面で選んだパーツへの「これを太くして」は、`query selection` で胴体を見つけて直した。
- 新しい版のバイナリで中継役を動かすと、古い版の常駐プロセスを止めて新しい版を起動し、開いていたエディタ画面もつなぎ直した。
- Blockbench 5.2.4 で、保存した3つの `.bbmodel` がテクスチャ付きで開けた。アウトライナーの階層も「最近開いたモデル」のサムネイルも正しかった。

見つけて直したこと：

- Claude が「保存にもロックが要る」と思い込んでいた。LOCK_LOST のあとで保存をやり直さずに `lock_request` を送ったり、「ロックを返してくれたら保存します」と言ったりした。実際には、保存と書き出しはロックなしでできる。そこで、help の workflow、lock、errors、LOCK_LOST の `next:`、`lock_request` の結果、スキル、contract §5、usage.md にそう書き足した。直したあとで同じ場面を試すと、Claude は LOCK_LOST の要約を読んでから、そのまま保存した。
- usage.md に、ツールを使うたびの確認を省くための許可の名前を足した（プラグインは `mcp__plugin_tsumiki_tsumiki`、`.mcp.json` は `mcp__tsumiki`）。

気づいたこと（直していない）：

- `claude -p --resume` は、呼び出すたびに `tsumiki mcp` を起動し直すので、別の接続になる。そのため最初の呼び出しが NO_MODEL_SELECTED になり（Claude は list と select で戻る）、前の接続あての LOCK_LOST は届かない。どちらも仕様どおり。対話のセッションでは中継役が続くので起きない。1つのプロセスに続けてメッセージを送る形で、LOCK_LOST と変更の要約が届くことも確かめた。
- アイテムモデルを書き出すときの親は、contract どおり `minecraft:block/block` になる。そのため、手に持ったときやインベントリでは、ブロックと同じ見え方になる（Claude も指摘した）。アイテムの既定の親や `display` をどうするか、決めておくとよい。
- 人間の操作の履歴のラベルは ID だけになる（例：「c15 を非表示」）。LOCK_LOST の要約には名前と変わった値も出る（`~ c15 tail_end visible(false)`）ので、Claude は困らなかった。

## 引き継ぎ事項

これからの担当への申し送りです。

- **リリースのタグとブランチ**（2026-12-14）：クラウドのセッションからは、タグを作れません（タグの git push も、GitHub の API の `git/tags` も拒まれる）。リリースのタグは、ユーザーの PC の手元の複製から push します（Remote Control）。ブランチの push は、決められた作業ブランチのほか、wip/implementation への早送りも通りました。v0.2.1 の版上げ（`634767e`）とその記録は、ブランチ `claude/project-thread-jzqw5n` から main にマージし（#5、#6）、wip/implementation も同じところへ早送りしました（ユーザーの依頼）。v0.3.0（2026-12-16）では、main へのマージが自動モードに止められたので、ユーザーに決定のカードで確かめてからマージしました。#10 で wip/implementation を main にマージしたので、wip/implementation は main（#7 から #10 と、その記録）へ早送りできます（`git merge --ff-only origin/main`）。
- **server からつなぎの段階へ**：`internal/webui/ui/dist` は git の管理外です。画面を変えたら `npm run build` をやり直してから Go のバイナリを作ってください（e2e テストのバイナリにも、そのとき dist にある画面が入ります）。
- **チャットの中のビューア（MCP Apps）を試す**：Claude Code は MCP Apps を描かないので、Claude Code では何も変わりません。実物は Claude Desktop で、`tsumiki mcp` をつなぐ（.mcpb の拡張機能か `claude_desktop_config.json`）と見られます。手元で確かめるときは、公式の SDK `@modelcontextprotocol/ext-apps` の `AppBridge`（ホスト側）を使い捨てのページに置き、MCP クライアント（拡張を `capabilities.extensions` で宣言する）で中継役とつなぎ、リソースの HTML を既定の CSP 付きの iframe（`sandbox="allow-scripts allow-same-origin"`）に入れます。拡張を宣言しないクライアントには、ビューアに関わるものは何も見えません（宣言の有無を取り違えると、何も出ないように見えます）。`viewer.html` がビルドされていないときも同じです。
- **viewport からほかの画面へ**：3D ビューは `editor.onViewCommand` の `focus_selection` に対応しています。いまはこれを送るボタンもキーもありません。Claude の変更は `editor.onClaudeChange` で 3D ビューに届き、`follow.ts` がカメラの動きを決めます（ViewCommand の `follow` で、最後の変更を映し直します）。
- **relay と CLI の動き**：
  - 中継役は、常駐プロセスの PID が変わったとき（再起動）と、選んでいたはずなのに NO_MODEL_SELECTED が返ったとき（セッションを持たない新しいプロトコルで再起動に気づけなかったとき）に、最後に選んだモデルを黙って選び直してから呼び出しをやり直します。
  - 呼び出しをやり直すのは、届いていないことが確かなとき（接続の拒否、セッションがない、トークンの拒否）に1回だけです。ほかの失敗は INTERNAL で「`model info` で確かめてから」と返します。
  - `tsumiki serve` は、同じワークスペースの常駐プロセスが動いていれば起動しません。ポートがほかのプログラムに使われていれば、`tsumiki open` がポートを移すと案内します（移すのは中継役と `open` の仕事）。
  - e2e テストは `go build` でバイナリを作るので、数秒から数十秒かかります。`go test -short` で省けます。
- **実際の Claude Code で試す方法**：
  - Claude デスクトップアプリに入っている claude.exe は CLI として使えます（`auth login` が要ります）。
  - テスト用の Mod で、`claude -p --model sonnet --output-format stream-json --verbose --permission-prompts none --allowedTools mcp__tsumiki --strict-mcp-config --mcp-config .mcp.json` のように動かします。
  - このセッションの環境変数（`CLAUDE*`、`ANTHROPIC_*`）は外し、`TSUMIKI_HOME` と、作ったバイナリのある PATH を渡します。
  - `--strict-mcp-config` を付けないと、アカウントのコネクタ（メールなど）も読み込まれます。
  - プラグインで試すときは `--plugin-dir plugins/tsumiki` を付け、`TSUMIKI_BIN` に作ったバイナリを指定します（指定しないと、起動役がプラグインの版のリリースを `~/.tsumiki/bin/` に落とします。`TSUMIKI_HOME` を使い捨てのフォルダにすれば、本物の `~/.tsumiki` には触りません）。マーケットプレイスからの導入を試すときは、`CLAUDE_CONFIG_DIR` を使い捨てのフォルダにすると、ユーザーの設定を変えずに済みます（`claude plugin` と `claude mcp list` はログインなしで動く）。
- **プラグインの起動役の実行権限**：`plugins/tsumiki/bin/tsumiki` は Git で実行権限（100755）が要ります。Windows では Git が権限を見ないので、初めてコミットするときに `git update-index --chmod=+x plugins/tsumiki/bin/tsumiki` を実行します。CI の Ubuntu と macOS のテスト（`TestPluginManifests`）が、権限がないと失敗します。改行は `.gitattributes` で決まります（sh は LF、`.cmd` と `.ps1` は CRLF）。
  - 何度かのやり取りで同じ接続を保つには、`--input-format stream-json` で1つのプロセスにメッセージを続けて送ります。
- **契約からの小さな逸脱**（各パッケージのコメントにも書いてあります）：
  - ops：`mirror_copy` で y 軸か z 軸に沿って反転するときは、UV を幾何的に正しい向きに反転します。`set_model` は面ごとの UV を拡大縮小せず、UV がはみ出すと警告します。
  - bbmodel：書き出し先のパスがないテクスチャだけは、画素が失われないよう `source`（データ URL）で埋め込みます。
  - workspace：`init` のオプションで明示した値は、既存の設定を上書きします。ホームフォルダの `~/.tsumiki` はワークスペースとして扱いません。壊れた `workspaces.json` は `.broken` という名前に変えて退避し、作り直します。
  - core：空の `ops` の `Edit` は INVALID_OP です。`Request` は Claude だけ、`ForceTake` は人間だけが使えます（ほかは INVALID_OP）。Windows と macOS では、`Get` は大文字と小文字だけが違う ID でも読み込み済みのモデルを返します（同じファイルを2つ開かないため）。Claude の `Edit` は、操作の検証より先にロックを取ります（失敗した呼び出しでもロックは残り、60秒で切れます）。
  - mcpserver：query の outline の列は、2つの空白で区切って揃えます（spec の例とは空白の数が少し違います）。outline と element では、知らない ID は NOT_FOUND にします。ツールの引数は厳しく読み、知らない引数は INVALID_OP にします。モデルに結びつかないエラーには `[id]` を付けません。第6組で、中継役のために `LocalResult`（help をその場で答える）と `ErrorResult` を公開し、NO_WORKSPACE の `next:` と help の errors の行を足しました。つなぐ段階で、保存と書き出しはロックなしでできることを、help、LOCK_LOST の `next:`、`lock_request` の結果に書き足しました（contract §5 も同じく直しました）。
  - server：ExtraOrigins の Host も許します。HTML には `X-Frame-Options: DENY` も付けます。画面がビルドされていないときの案内ページは、webui パッケージのものを使います（Options は変えていません）。
  - relay：トークンを拒否された（401）ときも、届いていないので1回だけやり直します。常駐プロセスは作業フォルダを `~/.tsumiki` にして起動します（プロジェクトのフォルダを使用中のままにしないため）。
  - CLI：`init`、`open` などの旗は、位置の引数の後にも書けます。`TSUMIKI_WORKSPACE` を見るのは `mcp` だけで、ほかのコマンドは今いるフォルダからワークスペースを探します。`serve --log-file` のログは 10 MiB を超えると `daemon.log.1` に移してから書き始めます。`init --mcp-json` は、すでにある `tsumiki` の項目を書き換えません。`open` は、まだないモデルの ID なら stderr に知らせます（URL は出します）。
  - uv：UV のドラッグは、ポインターが実際に動いてからロックを取ります（クリックだけなら選択だけ）。UV パネルで面をクリックすると、そのキューブを選びます。描画モードでは右ボタンがサブの色で描くので、移動（パン）は中ボタンだけです。UV パネルにも描画の道具のボタンを置きました（上のバーと同じ働き）。

## 付録：サブエージェントへの指示

第4組から第6組の担当（core、viewport、mcpserver、server、relay、uv）への指示の原文は、終わったので消しました（git の履歴に残っています）。「見直し」でサブエージェントを使う場合も、次の共通の前置きを守らせます。

- contract.md の第0節の決まりに従う。
- 担当外のファイルは触らず、雛形の API を変えず、依存を増やさない。
- 自分のパッケージだけをビルド・テストする。
- Blockbench のコードを写さない。
