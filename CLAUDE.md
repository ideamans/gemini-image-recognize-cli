# CLAUDE.md — gemini-image-recognize-cli

Gemini で画像を認識してテキスト化する Go CLI。社内画像検索のテキストインデックス
生成が主用途で、バッチ処理とエージェントのループから呼ばれることを前提にしている。

**リポジトリ名は `gemini-image-recognize-cli`、バイナリ名は `gemini-image-recognize`**
（goreleaser の `project_name` もバイナリ名側。配布アーカイブに `-cli` は付かない）。

## 構成

| 場所 | 役割 |
| --- | --- |
| `cmd/` | cobra のコマンド定義。フラグの解釈と出力整形だけを行う |
| `cmd/gemini-image-recognize/main.go` | エントリポイント。`--llm` の後方互換もここ |
| `internal/gemini/` | API 層。cobra を知らない。解決済みの資格情報を受け取るだけ |
| `internal/config/` | 資格情報と設定の解決（フラグ > 環境変数 > プロファイル） |
| `internal/imageprep/` | 上限に収めるまでの段階的な縮小・変換 |
| `internal/modelcache/` | エイリアス（pro/flash/flash-lite）→ 具体的なモデルIDの解決とキャッシュ |
| `internal/llmdocs/` | LLMナレッジの原本。`90-commands.md` だけ生成物 |
| `plugins/gemini-image-recognize-cli/` | 配布するプラグイン（Claude / gh skill 共用） |

## 変更時の必須手順

**機能を追加した、フラグを増やした、既存の挙動を変えた — このいずれかをしたら、
3か所すべてを更新してから終わること。**

| 更新先 | 対象 | やり方 |
| --- | --- | --- |
| ① ドキュメント | `README.md` | 手で更新。使い方が変わったときのみ |
| ② ヘルプ | cobra の `Short` / `Long` / `Example` / フラグ説明 | コード内 |
| ③ **LLMナレッジ** | `internal/llmdocs/00-guide.md` ほか手書き章 | 鉄則・認証・ワークフロー・失敗モードが変わったら |
| | `internal/llmdocs/90-commands.md` | **生成物。手編集しない** → `go generate ./...` |
| | `plugins/gemini-image-recognize-cli/skills/*/SKILL.md` | 手順や前提が変わったとき |
| | `context7.json` の `rules` | 新しい落とし穴が生まれたとき |

③ を忘れやすい。ドキュメントとヘルプは人間が読んで気づくが、**LLMナレッジが
古いことには誰も気づかない**（エージェントが黙って間違えるだけ）。

判断に迷ったときの目安:

- 新しいサブコマンド／フラグを足した → ② と `go generate`。使い方が非自明なら
  `00-guide.md` にも
- **既定値を変えた（`--max-bytes` / `--max-dimension` / `--model` / `--format`
  / `--concurrency`）→ ①②③すべて。** 既定値はエージェントが前提として扱うので、
  黙って変えると呼び出し側の想定が崩れる
- API の挙動でドキュメントに書かれていない罠を見つけた → `10-pipeline.md` か
  `20-models.md` と `00-guide.md` の失敗モード表、`context7.json` の `rules`

## この CLI 固有の注意

- **`internal/gemini` から `os.Getenv` を呼ばない。** 環境変数を読むのは
  `internal/config` だけ。この分離が「環境変数がプロファイルに勝つ」を
  1か所で保証している
- **画像デコーダは pure Go のものだけ**（`image/*` と `golang.org/x/image`）。
  リリースは `CGO_ENABLED=0` なので、cgo を要する HEIC デコーダは足せない。
  HEIC は「上限内ならそのまま通す、超えていればエラー」で確定
- **Gemini 2.x と 3.x で thinking の指定方法が違う**（`thinkingBudget` /
  `thinkingLevel`）。片方を他方に送ると HTTP 400。両方省略が既定
- **モデルのエイリアス解決は「素の名前だけ」を候補にする正規表現に依存している**
  （`gemini-<version>-(pro|flash|flash-lite)` 完全一致）。ここを緩めると
  `-preview` や `gemini-2.5-flash-image` を拾い、`flash` が `flash-lite` を
  拾うようになる。`internal/gemini/models_test.go` の実データがその番人

## 確認

```bash
gofmt -l .
go vet ./...
go generate ./...     # 生成物を作り直す
git diff --exit-code  # 差分が出たらコミット漏れ
go test ./...         # SKILL.md 検証とバージョン整合を含む
go run ./cmd/gemini-image-recognize llm | head
```

CI も同じことをする。ローカルで通してから push すること。

## リリース

`cmd/root.go` の `PluginVersion` と `plugins/.../plugin.json` の `version` を
同じコミットで上げ、同じ値のタグを打つ。release.yml が3者の一致を検証して
から goreleaser を回す。

## 参照

- 標準: <https://github.com/ideamans/go-llm-cli-kit/blob/main/LLM.md>
- 生成物と原本の対応: `.claude/rules/ai-artifacts-policy.md`
- 再生成: `/regen-ai`
- 配布手順: `plugins/gemini-image-recognize-cli/PUBLISH.md`
