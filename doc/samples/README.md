# サンプル（グラデーションとノイズの試し）

2026-12-07 に、テクスチャのグラデーション（[gradient-study.md](../gradient-study.md)）を実装したあとで作った、2つのブロックモデルです。テストの成果物として残しています。

作ったのは、開発をしていた Claude Code のセッションです。使い捨てのワークスペースで、Tsumiki の MCP ツール（`model`、`edit`、`texture`、`render`）を小さなクライアントから直接呼びました。Claude Code にプラグインでつないで頼んだものではありません。

| モデル | テーマ | 見どころ |
| --- | --- | --- |
| `block/future_machine` | 近未来的な機械 | 光るコアと上の結晶に、色の並びのグラデーション（`paint_face` の `color` に5色と3色）。白い外装と黒鉛色の金属は、ほとんど同じ色2〜3色のゆるやかなグラデーション（`angle` 135、左上が明るい）に `bevel` を重ねた。光るラインにも、上や中ほどが明るい小さなグラデーション（`rect`） |
| `block/medieval_workbench` | 中世の木製工作台 | 木の面に `noise`（天板と棚 0.2、脚・枠・万力・木箱 0.15〜0.2、鉄の取っ手と木槌の柄 0.1）。天板は弱いグラデーションとノイズを重ねた。板の継ぎ目、釘、木目の筋、節、鉄の帯は、ノイズなしで上から描いた |

![近未来的な機械](renders/future_machine-iso.png)
![中世の木製工作台](renders/medieval_workbench-iso.png)

4方向の画像：[future_machine-sheet.png](renders/future_machine-sheet.png)、[medieval_workbench-sheet.png](renders/medieval_workbench-sheet.png)

## 中身

- このフォルダは、それ自体が Tsumiki のワークスペースです（`.tsumiki/workspace.json`、mod id `gradtest`）。`tsumiki serve --workspace doc/samples` で開けます。
- `models/block/*.bbmodel` は Blockbench でも開けます。テクスチャは `src/main/resources/assets/gradtest/textures/block/` の PNG を、相対パスで参照しています。
- `.tsumiki/models/block/*.json` は、Tsumiki の短い ID（c1、t1 など）の対応です。
- `ops/` には、送った操作の引数（`edit` と `texture` の arguments）を、そのまま入れています。モデルは `model` の `{"action":"new","model":"block/<名前>","texture_size":[64,64]}` で作りました。そのあと番号の順に送ると、同じものができます。
  - 近未来的な機械：1 形、2 塗り、3 単色の面をゆるやかなグラデーションに塗り直し、4 黒鉛色の幅を広げて塗り直し。
  - 中世の木製工作台：1 形、2 塗り。
- `renders/` には、最後の状態を `render` で描いた画像（640px の斜めからの図と、512px の4方向の図）を入れています。

## 作って分かったこと

- **グラデーション**：大きな面を単色で塗る代わりに、ほとんど同じ色2〜3色でゆるやかに変えると、マイクラの金属ブロックのような「味」が出ます。暗い色では変化が見えにくいので、白い面より色の幅を広くしました（白 #f2f5f8〜#d0d7e0、黒鉛色 #47515f〜#262c35）。
- **ノイズ**：0.1〜0.2 では、ピクセルごとの明るさが ±2〜4% 揺れる程度です。4方向の小さい図ではほとんど見えず、640px で木の表面のむらに見えます。変わるのは明るさだけで、向きはありません。木目らしさは、描いた筋や継ぎ目から出ています。ノイズを付けられるのは `paint_face` だけなので、面全体にしか掛けられません（板ごとに色を変えようとして `rect` で塗ると、そこだけノイズが消えます）。
- **UV**：ブロックの既定の UV では、どの面も 16×16 の同じ範囲を使います。部品ごとに模様を変えると重なってしまうので、テクスチャの範囲を 64×64 にして、面ごとの UV を手で割り当てました（同じ見た目の面は同じ範囲を共有し、隠れる面は消しました）。面ごとの UV のモデルでは、`auto_uv` は既定の UV に戻すだけで、重ならないように並べてはくれません。
