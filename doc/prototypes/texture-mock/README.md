# texture-mock（検討用の試作）

[texture-study.md](../../texture-study.md) の見本の画像を作った、使い捨ての小さなプログラムです。Tsumiki の本体とは別の Go モジュールで、Tsumiki からは使いません。本体の `go vet ./...` と `go test ./...` の対象にもなりません（入れ子のモジュールは `./...` から外れるため）。標準ライブラリだけで動きます。

実装するときの出発点として残しました。どの手順も、見た目を確かめながら値を決めています（決めた値と理由は texture-study.md の「試作で分かったこと」）。製品のコードとしての作り（引数の検査、テスト、エラー）はありません。

## 動かし方

```
go run . final       # グラデーションと重ね方（images/texture-gradient.png）
go run . angles      # 起点・角度・長さと、エディタでの調整のイメージ（images/texture-gradient-angles.png）
go run . materials   # 質感のひな形：丸石、木材、金属（images/texture-materials-1.png）
go run . materials2  # 質感のひな形：石と土、自然、魔法・特殊（images/texture-materials-2.png）
go run . explore     # ディザの付け方の比べ方（文書には載せていない）
```

それぞれ、文字入りの `<mode>.html` と、文字なしの確認用の `<mode>.png` を書き出します。文書の画像は、HTML をヘッドレスの Chrome で撮りました（Windows の例。`--user-data-dir` には作業用の空のフォルダを渡します）。

```
chrome --headless=new --hide-scrollbars --force-device-scale-factor=1 --window-size=968,880 --user-data-dir=<作業用フォルダ> --screenshot=out.png file:///<このフォルダ>/materials.html
```

`final` だけは高さを 860 にしました。

## ファイル

| ファイル | 中身 |
| --- | --- |
| `main.go` | グラデーション（直線と放射、段、ディザ）、重ね方（置き換え、over、乗算、スクリーン）、画像と HTML の書き出し、`final` と `angles` の見本 |
| `materials.go` | 色の段を1色から作る手順、明暗の段の地図（`idxMap`）、丸石（`cobbleDome`）、板、丸太の断面と側面、金属、ヘアライン |
| `materials2.go` | レンガ、石レンガ、砂利、土、砂、草の側面、葉、羊毛、鉱石、氷、水晶、黒曜石風、ガラス、光る石、光る筋の石 |
| `sheet_materials.go` | `materials` と `materials2` の見本の並べ方と色 |

`materials.go` の `cobbleMap` は、最初に作った角張って見える丸石です（見本には使っていません。比べるために残しました）。
