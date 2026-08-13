# gemini-image-recognize

Turn images into text with Google's Gemini API, from the command line.

```bash
$ gemini-image-recognize recognize photo.jpg
各種JavaScriptフレームワークのパフォーマンス測定結果を示すベンチマーク比較表の画像。左列に
「create rows」「replace all rows」などの操作項目が並び、各セルには実行時間と標準偏差が…
```

Built to fill a text search index: the default prompt asks for a compact
description in one language, with short visible text transcribed verbatim. It is
non-interactive, so it works the same from a shell, from CI, and from an agent
loop.

- **Fits the upload ceiling for you.** Sends the original untouched when it
  already fits, otherwise re-encodes to JPEG and steps the resolution down until
  it does — recording every attempt it made.
- **Follows Gemini's releases.** `--model flash` resolves to the newest stable
  flash by listing what your key can actually see, and caches the answer for a
  day. Pin a concrete id when you need the corpus to stay comparable.
- **Batch-shaped.** Many files per invocation or one, four in flight, JSON Lines
  output in input order, failures included, non-zero exit if any image failed.
- **No setup required.** `GEMINI_API_KEY` in the environment is enough; named
  profiles exist for holding several keys on one machine.

## Install

```bash
go install github.com/ideamans/gemini-image-recognize-cli/cmd/gemini-image-recognize@latest
```

Or download a binary from
[Releases](https://github.com/ideamans/gemini-image-recognize-cli/releases). The
archives are named `gemini-image-recognize_<version>_<os>_<arch>`.

## Getting started

```bash
export GEMINI_API_KEY=...            # https://aistudio.google.com/apikey
gemini-image-recognize auth status   # makes one free call to prove the key works
gemini-image-recognize recognize photo.jpg
```

Or store the key instead of exporting it:

```bash
gemini-image-recognize configure --key-file ~/gemini.key
gemini-image-recognize configure --profile client-a --key-file ~/client-a.key
gemini-image-recognize --profile client-a recognize photo.jpg
```

The environment always beats a stored profile, which is what lets the same
binary work on a laptop with five profiles and on a CI runner with none.

## Usage

```bash
# one image, description on stdout and nothing else
gemini-image-recognize recognize photo.jpg

# describe it in English, and keep it short
gemini-image-recognize recognize photo.jpg --language en --chars 120

# read the text out of a screenshot
gemini-image-recognize recognize shot.png --chars 800

# index a folder into JSON Lines (four requests in flight by default)
gemini-image-recognize recognize --format jsonl shots/*.png > index.jsonl

# a list too long for a command line
find images -type f | gemini-image-recognize recognize --files-from - --format jsonl

# see exactly what would be sent, without sending it
gemini-image-recognize recognize photo.jpg --dry-run

# extra instructions on top of the built-in prompt
gemini-image-recognize recognize product.jpg --prompt 'Name the product category and any SKU printed on it.'

# from a pipe
curl -fsSL https://example.com/photo.jpg | gemini-image-recognize recognize -
```

### Models

| `--model` | Resolves to |
| --- | --- |
| `pro` | newest stable `gemini-<version>-pro` |
| `flash` | newest stable `gemini-<version>-flash` — the default |
| `flash-lite` | newest stable `gemini-<version>-flash-lite` |
| `gemini-3.1-flash-lite` | itself; a concrete id is used verbatim |

```bash
gemini-image-recognize models resolve     # what the aliases mean today
gemini-image-recognize models list        # everything this key can use
```

Resolution is cached in `~/.config/gemini-image-recognize/cache/models.json` for
24 hours (`--model-cache-ttl`, `--refresh-models`).

### Image handling

Sent untouched when the format is one the API accepts (JPEG, PNG, WebP, HEIC,
HEIF), the file is within `--max-bytes` (4 MiB) and the longest side is within
`--max-dimension` (2048). Otherwise re-encoded to JPEG at `--quality` (85) and
stepped down to three quarters of the longest side at a time, until it fits or
reaches `--min-dimension` (320) — at which point it fails rather than sending
something unreadable.

GIF, TIFF and BMP are always converted. HEIC/HEIF cannot be decoded in pure Go,
so an oversized one is an error telling you to convert it. EXIF orientation is
applied and transparency is flattened onto white when re-encoding.

### Output

`--format text` (default) prints the description alone — or, for several images,
under `==> path <==` headers, with failures on stderr. **Anything parsing the
output should use `--format jsonl`**: one record per input, in input order,
failures included.

```json
{"path":"a.jpg","ok":true,"text":"…","model":"gemini-3.6-flash",
 "usage":{"prompt_tokens":1363,"output_tokens":78,"thoughts_tokens":475,"total_tokens":1916},
 "image":{"mime_type":"image/jpeg","bytes":60123,"width":1024,"height":768,"converted":true,
          "source":{"bytes":257001,"format":"png","width":2048,"height":1536},
          "steps":[…]},
 "elapsed_ms":3729}
```

`--format json` is the same records as one indented array.

## Using this from an AI agent

The full reference is embedded in the binary, so it always matches the version
in hand:

```bash
gemini-image-recognize llm                 # Markdown
gemini-image-recognize llm --format json   # the same chapters as an array
```

For Claude Code, install the plugin instead — it ships a usage skill and an
install skill:

```
/plugin marketplace add ideamans/claude-public-plugins
/plugin install gemini-image-recognize-cli@ideamans-plugins
```

Other agents read the same files:

```bash
gh skill install ideamans/gemini-image-recognize-cli/plugins/gemini-image-recognize-cli/skills/gemini-image-recognize-usage --agent copilot
```

## Escape hatch

Anything this CLI does not wrap, with the resolved credentials and the same
retry policy:

```bash
gemini-image-recognize api /v1beta/models
gemini-image-recognize api -X POST /v1beta/models/gemini-2.5-flash:countTokens --data @body.json
```

## License

MIT © Ideamans Inc.
