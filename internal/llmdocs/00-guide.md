# gemini-image-recognize — Gemini image recognition CLI (reference for AI agents)

`gemini-image-recognize` turns an image into text with Google's Gemini API
(<https://ai.google.dev/api>). It reads flags and environment variables only and
never prompts, so it is safe to run from scripts, batch jobs and agent loops.
The description goes to **stdout**; warnings, progress and errors go to
**stderr** prefixed with `Error:`; the exit code is 0 on success and non-zero if
any image failed.

It was built to fill a text search index: the default prompt asks for a compact
description in one language, with short visible text transcribed verbatim.

This reference is embedded in the binary — `gemini-image-recognize llm` always
describes the exact version you are running, and beats anything you remember
about it.

## Ground rules

1. **Parse `--format jsonl`, never the text output.** Text output of a batch is
   for humans: it prints `==> path <==` headers between descriptions and
   suppresses failed images entirely. `jsonl` gives one self-describing record
   per image, in input order, including the failures.
2. **Do not resize or convert the image first.** Hand over the original file.
   Shrinking to fit is what this CLI does, it records every step it took, and a
   second resize before it only loses detail. See `10-pipeline.md`.
3. **`--chars` is a target handed to the model, not a limit.** Descriptions come
   back near it, not at it. Never assert an exact length, and never truncate the
   answer to make it fit — the tail is usually the transcribed text.
4. **Pin the model when the index has to stay comparable.** `flash` resolves to
   whatever the newest stable flash is *today*; a batch run next month may use a
   different model and describe things differently. For a stable corpus pass a
   concrete id (`--model gemini-3.1-flash-lite`) and record it alongside the
   text. See `20-models.md`.
5. **Every image is one paid API call.** Check with `--dry-run` first — it runs
   the whole pipeline, prints what would be sent, and calls nothing. For bulk
   work use `--model flash-lite`.
6. **Never pass the API key as a flag value.** Use `GEMINI_API_KEY` in the
   environment or `configure --key-file`; a key in `--api-key` lands in shell
   history and in the process list. Never echo a key back into a conversation.

## Authentication

The API needs one key, from <https://aistudio.google.com/apikey>.

### Resolution order (first match wins)

1. `--api-key` on the command line.
2. The environment: **`GEMINI_API_KEY`**, or the accepted aliases
   `GOOGLE_API_KEY`, `GOOGLE_GENERATIVE_AI_API_KEY`,
   `GEMINI_IMAGE_RECOGNIZE_API_KEY`.
3. A stored profile: `--profile`, else `$GEMINI_IMAGE_RECOGNIZE_PROFILE`, else
   `default_profile` in `config.toml`.

**The environment beats every profile.** That is deliberate: it is what makes one
binary work on a laptop holding five profiles and on a CI runner holding none. No
`configure` step is ever required — a key in the environment is enough for every
command.

### Configuration files

```
~/.config/gemini-image-recognize/     (or $XDG_CONFIG_HOME/..., mode 0700)
├── config.toml                       (mode 0600) profile settings — no secrets
├── credentials.json                  (mode 0600) the API keys
└── cache/models.json                 (mode 0600) resolved model aliases
```

```toml
default_profile = "default"

[profiles.client-a]
model = "flash-lite"                  # optional default model for this profile
api_base = "https://..."              # optional endpoint override
```

Other environment variables: `GEMINI_IMAGE_RECOGNIZE_MODEL` (default model),
`GEMINI_API_BASE` / `GEMINI_IMAGE_RECOGNIZE_API_BASE` (endpoint),
`XDG_CONFIG_HOME`. `.env` files are never read.

### Verifying

```bash
gemini-image-recognize auth status
```

Names the credential source (`env` or `profile:<name>`), shows the last four
characters of the key and nothing more, and makes one free API call to prove the
key works. It exits non-zero when there is no usable credential, and says which
of the two ways to supply one is missing.

## Which command answers which question

| The user asks | Command |
| --- | --- |
| "what is in this image?" | `gemini-image-recognize recognize photo.jpg` |
| "index this folder for search" | `recognize --format jsonl --concurrency 4 dir/*.jpg > index.jsonl` |
| "index ten thousand files" | `find dir -name '*.jpg' \| recognize --files-from - --format jsonl` |
| "transcribe the text in this screenshot" | `recognize shot.png --chars 800` |
| "describe it in English" | `recognize photo.jpg --language en` |
| "what would this cost / what gets sent?" | `recognize photo.jpg --dry-run` |
| "which model is `flash` right now?" | `gemini-image-recognize models resolve` |
| "what models can this key use?" | `gemini-image-recognize models list` |
| "is my key working?" | `gemini-image-recognize auth status` |
| "switch to the other account" | `gemini-image-recognize profiles use client-a` |
| anything not wrapped here | `gemini-image-recognize api /v1beta/...` |

## Typical workflows

One image, description on stdout and nothing else — this is the form to call
from a loop:

```bash
gemini-image-recognize recognize photo.jpg
```

A folder into a JSON Lines index, four requests in flight:

```bash
gemini-image-recognize recognize --format jsonl --concurrency 4 shots/*.png > index.jsonl
jq -r 'select(.ok) | [.path, .text] | @tsv' index.jsonl
```

Longer transcription from a document scan, on the cheapest tier:

```bash
gemini-image-recognize recognize scan.jpg --model flash-lite --chars 800
```

Extra instructions on top of the built-in prompt:

```bash
gemini-image-recognize recognize product.jpg --prompt 'Name the product category and any SKU printed on the packaging.'
```

Two accounts:

```bash
gemini-image-recognize configure --profile client-a --key-file key.txt
gemini-image-recognize --profile client-a recognize photo.jpg
```

## Failure modes

| Symptom | Cause | Fix |
| --- | --- | --- |
| `no API key found` | nothing configured | `export GEMINI_API_KEY=...` |
| HTTP 400 `API key not valid` | wrong or revoked key | check with `auth status` |
| HTTP 429 | free-tier rate limit | already retried with backoff; lower `--concurrency`, or space the calls out |
| HTTP 400 with `--thinking-budget` | Gemini 3.x rejects it | use `--thinking-level low` on 3.x, `--thinking-budget` on 2.x |
| `the model refused to describe this image` | safety filter | not retryable; record the failure and move on |
| `could not get the image under ...` | image too dense to fit the ceiling | raise `--max-bytes`, or lower `--min-dimension` |
| `HEIC/HEIF cannot be resized` | no pure-Go HEIC decoder | it passes through untouched when it already fits; otherwise convert with `sips` or `magick` |
| `unrecognised image format` | not an image, or a format not supported | see `10-pipeline.md` for the list |
| the description mentions nothing in the image | the wrong file was read | check `.image.source` in the JSON output |

## What this CLI will not do

- **No structured extraction yet.** `--format json` wraps the description and
  metadata; it does not make the model emit a schema. There is no
  `--response-schema`. To pull fields out, ask for them in `--prompt` and parse
  the text, or call `api` directly.
- **No video, audio or PDF.** Images only. A PDF page has to be rasterised
  first.
- **No HEIC/HEIF resizing** — only pass-through. See `10-pipeline.md`.
- **No file listing or recursion.** Give it paths, a glob, or `--files-from`.
- **No caching of descriptions.** The same image sent twice costs twice; skip
  work you have already done by checking your own index first.
- **No token or cost estimate before the call.** `--dry-run` shows the bytes and
  the prompt; the token count only comes back with the response, in
  `.usage`.
