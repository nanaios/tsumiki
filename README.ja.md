# Tsumiki

[English](README.md)

Tsumiki（積み木）は、Minecraft Java 版の Mod 開発向けのモデルエディタです。Claude が MCP 経由でモデルを作り、直し、テクスチャを塗ります。人間はその様子をブラウザでリアルタイムに見ながら、Blockbench 風のエディタで手直しできます。

> **現状：プレリリース（v0.1.0）です。** 設計した機能はすべて実装してテストし、実際の Claude Code でも使いました。エンティティ、ブロック、アイテムのモデル作り、Claude と人間のロックの受け渡し、保存した `.bbmodel` を Blockbench で開くことを確かめています。書き出した JSON モデルをゲームで読み込めるかと、マーケットプレイスからのプラグインの導入は、まだ確かめていません。問題があれば [Issues](https://github.com/nanaios/tsumiki/issues) で知らせてください。進み具合は [doc/progress.md](doc/progress.md) にあります。

## 機能

- **MCP で操作**：粒度の粗いツールが6個です（`model`、`query`、`edit`、`texture`、`render`、`help`）。結果は要約と差分で返し、詳しい説明は必要なときだけ読み込むので、コンテキストをあまり消費しません。
- **Blockbench に近い操作感**：アウトライナー、移動・リサイズ・回転・原点のハンドル付きの 3D ビュー、プロパティ欄、元に戻す・やり直すがあり、ショートカットも Blockbench の既定に揃えています。真似ているのは操作感だけで、コードは流用していません。
- **テクスチャを描く機能**：2D の UV エディタでも、3D モデルの表面にも直接描けます（ペン、消しゴム、塗りつぶし、スポイト、直線、矩形）。Claude は面単位でもピクセル単位でも描けます。
- **編集できるのは常に1人**：ロックはモデルごとに1つです。Claude が持っている間、人間は見るだけになります。人間が持っている間、Claude は待ちます。人間は確認ダイアログを経て、いつでもロックを取り戻せます。
- **複数のモデルを同時に開ける**：1ページに1モデル（`/?model=entity/wolf`）で、ワークスペース内のモデルをいくつでも同時に開けます。Claude Code のセッションを複数立ち上げて、別々のモデルを並行して作ることもできます。
- **Minecraft 1.21 系、NeoForge と Fabric に対応**：エンティティ（Box UV）、ブロックとアイテム（面ごとの UV）のモデルを扱います。Blockbench 互換の `.bbmodel` と、`assets` の PNG テクスチャで保存し、ブロックとアイテムは JSON モデルを書き出せます。

## インストール

[Releases](https://github.com/nanaios/tsumiki/releases) から自分の OS 用のファイルを落とし、`tsumiki`（Windows では `tsumiki.exe`）を PATH の通ったフォルダに置きます。

ソースからビルドするときは Go 1.26 以降と Node.js 22 以降が必要です。`make`（macOS、Linux）か `scripts\build.ps1`（Windows）を実行します。

## はじめ方

1. Mod のフォルダ（`build.gradle` があるフォルダ）で実行します。

   ```
   tsumiki init
   ```

2. Claude Code につなぎます。プラグインを入れるか、

   ```
   /plugin marketplace add nanaios/tsumiki
   /plugin install tsumiki@tsumiki
   ```

   プロジェクトの `.mcp.json` に次を書きます（ポートも秘密情報も入りません）。

   ```json
   { "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }
   ```

3. Claude にモデルを頼みます（例：「狼のエンティティモデルを作って」）。Claude がエディタの URL を教えるので、Claude デスクトップアプリの内蔵ブラウザ（ほかのブラウザでも可）で開いて、見ながら手直しします。`tsumiki open` でも URL が分かります。

詳しい使い方は [doc/usage.md](doc/usage.md) にあります。

## 構成

- ワークスペース（Mod のソースフォルダ）1つにつき、Go の小さな常駐プロセスが1つ動きます。このプロセスが MCP、エディタ画面、WebSocket による配信を受け持ち、モデルの正しいデータを持ちます。Claude の編集も人間の編集も1か所を通り、ロックを確かめてから丸ごと適用し、元に戻すための履歴を残します。
- エディタは Svelte と three.js（WebGL2）で作り、Go のバイナリに埋め込んでいます。
- Claude Code は `tsumiki mcp` を stdio の MCP サーバーとして起動します。これは中継役で、ワークスペースを見つけ、必要なら常駐プロセスを起動して、トークンを付けてツールの呼び出しを受け渡します。
- 常駐プロセスは `127.0.0.1` でのみ待ち受けます。MCP のトークンは `~/.tsumiki/` に、本人だけが読める形で置きます。

## 開発

- テスト：`make test`（または `go test ./...` と、`web/` での `npm test`）
- エディタの開発：ワークスペースで `TSUMIKI_DEV_ORIGINS=http://localhost:5173 tsumiki serve` を動かし、`web/` で `npm run dev` を実行します（ポートが 47300 でなければ `TSUMIKI_PORT` で指定）。
- 設計資料は [doc/](doc/) にあります。実装の取り決め（英語）は [doc/contract.md](doc/contract.md) です。

## ライセンス

[MIT](LICENSE)

## 免責事項

Tsumiki は Minecraft の公式製品ではなく、Mojang や Microsoft とは関係がありません。Blockbench とも関係はありません。
