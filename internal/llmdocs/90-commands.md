# Command catalog

Generated from the cobra command tree by `go generate ./...`. Do not edit by hand — edit the command definitions instead.

## Global flags

| flag | type | default | description |
| --- | --- | --- | --- |
| `--api-base` | string | — | Gemini API base URL (env: GEMINI_API_BASE) |
| `--api-key` | string | — | Gemini API key (env: GEMINI_API_KEY) |
| `--dry-run` | bool | `false` | report what would happen and change nothing; no API call is made and no file is written |
| `--model-cache-ttl` | duration | `24h0m0s` | how long a resolved model alias is reused before the model list is fetched again |
| `--profile` | string | — | stored profile to use (env: GEMINI_IMAGE_RECOGNIZE_PROFILE) |
| `--refresh-models` | bool | `false` | fetch the model list now instead of using the cached resolution |
| `--retries` | int | `4` | retries after the first attempt, for HTTP 429 and 5xx |
| `--timeout` | duration | `2m0s` | timeout for a single HTTP attempt |

## `gemini-image-recognize api`

Call any Gemini API endpoint with the resolved credentials

Send a raw request to the Gemini API.

The escape hatch for everything this CLI does not wrap: it reuses the resolved
API key and base URL, applies the same retry policy, and writes the response
body to stdout untouched. A non-2xx response goes to stderr and exits 1.

The API is documented at https://ai.google.dev/api

```
gemini-image-recognize api <path>
```

Example:

```
gemini-image-recognize api /v1beta/models
  gemini-image-recognize api /v1beta/models/gemini-2.5-flash
  gemini-image-recognize api -X POST /v1beta/models/gemini-2.5-flash:countTokens --data @body.json
```

| flag | type | default | description |
| --- | --- | --- | --- |
| `-d`, `--data` | string | — | request body: a literal string, @file, or "-" for stdin |
| `-X`, `--method` | string | `GET` | HTTP method |
| `--query` | stringArray | `[]` | query parameter as key=value; repeatable |

## `gemini-image-recognize auth`

Inspect the credentials this CLI would use

### `gemini-image-recognize auth status`

Show which key would be used, and check that it works

Report the credentials that would be used, where they came from, and whether
they actually work.

Unless --offline is given this calls ListModels, which is free and is the
cheapest proof that the key is valid. It exits non-zero when there is no usable
credential, so it can gate a script.

It never prints the key: only the last four characters.

| flag | type | default | description |
| --- | --- | --- | --- |
| `--format` | string | `text` | output format: text, json |
| `--offline` | bool | `false` | do not call the API; report only what is configured |

## `gemini-image-recognize configure`

Store an API key as a named profile

Store a Gemini API key under ~/.config/gemini-image-recognize/.

The key goes into credentials.json (mode 0600); everything else goes into
config.toml, which is safe to share. The first profile created becomes the
default. --profile names the profile being written, defaulting to "default".

Nothing here is required to use the CLI: GEMINI_API_KEY in the environment beats
every profile and needs no setup at all. Profiles exist for holding several keys
on one machine.

Get a key at https://aistudio.google.com/apikey

Example:

```
# read the key from a file rather than the command line
  gemini-image-recognize configure --key-file ~/gemini.key

  # a second account, pinned to a cheaper tier
  gemini-image-recognize configure --profile client-a --key-file key.txt --model flash-lite
```

| flag | type | default | description |
| --- | --- | --- | --- |
| `--key-file` | string | — | file containing the API key; preferred over --api-key |
| `--model` | string | — | default model for this profile: pro, flash, flash-lite, or a concrete id |

## `gemini-image-recognize models`

List the models this key can use, and resolve the pro/flash/flash-lite aliases

### `gemini-image-recognize models clear-cache`

Delete the cached alias resolution

### `gemini-image-recognize models list`

List the models available to this API key

List the models the API key can see.

By default only models that support generateContent are listed, because those
are the only ones this CLI can use. This always calls the API; it does not read
the alias cache.

| flag | type | default | description |
| --- | --- | --- | --- |
| `--all` | bool | `false` | include models that cannot be used for recognition |
| `--format` | string | `text` | output format: text, json |

### `gemini-image-recognize models resolve`

Show the concrete model id an alias resolves to

Resolve pro / flash / flash-lite to the newest stable model of that tier.

Resolution reads the live model list and keeps the answer in
~/.config/gemini-image-recognize/cache/models.json for --model-cache-ttl (24h by
default), so a batch of a thousand images pays for one model listing rather than
a thousand.

Only plain released names are candidates: gemini-3.6-flash qualifies,
gemini-3-flash-preview and gemini-2.5-flash-image do not. A tier with no stable
model falls back to a built-in id and says so.

Pass a concrete id such as gemini-3.1-flash-lite to --model anywhere and it is
used verbatim, with no lookup at all.

```
gemini-image-recognize models resolve [alias]
```

Example:

```
gemini-image-recognize models resolve
  gemini-image-recognize models resolve flash --refresh-models
```

| flag | type | default | description |
| --- | --- | --- | --- |
| `--format` | string | `text` | output format: text, json |

## `gemini-image-recognize profiles`

List and switch stored credential profiles

### `gemini-image-recognize profiles list`

List stored profiles, marking the default

| flag | type | default | description |
| --- | --- | --- | --- |
| `--format` | string | `text` | output format: text, json |

### `gemini-image-recognize profiles remove`

Delete a profile and its stored API key

Delete a profile from config.toml and its key from credentials.json.

Removing the default profile clears default_profile rather than promoting
another one, so that the next command fails loudly instead of quietly spending
someone else's quota.

```
gemini-image-recognize profiles remove <name>
```

### `gemini-image-recognize profiles use`

Make a profile the default

```
gemini-image-recognize profiles use <name>
```

## `gemini-image-recognize recognize`

Describe images with Gemini and print the text

Send images to Gemini and print what they show.

Each image is shrunk to fit --max-bytes before it is sent: the original is used
untouched when it already fits and is in a format the API takes, and otherwise
it is re-encoded to JPEG and stepped down in resolution until it fits. Use
--dry-run to see exactly what would be sent without spending anything.

The default prompt is written for a text search index: a compact description in
one language, with short visible text transcribed verbatim. --chars sets the
target length (a guideline handed to the model, not a hard limit). --prompt adds
instructions on top; --replace-prompt throws the built-in prompt away entirely.

Reads from stdin when the path is "-". Exits non-zero if any image failed, after
attempting all of them.

```
gemini-image-recognize recognize <image>...
```

Aliases: describe

Example:

```
# one image, text on stdout and nothing else
  gemini-image-recognize recognize photo.jpg

  # a batch into a JSON Lines index, four at a time
  gemini-image-recognize recognize --format jsonl --concurrency 4 shots/*.png > index.jsonl

  # a large batch whose file list does not fit on a command line
  find shots -name '*.jpg' | gemini-image-recognize recognize --files-from - --format jsonl

  # cheapest tier, longer transcription, no API call
  gemini-image-recognize recognize scan.png --model flash-lite --chars 600 --dry-run
```

| flag | type | default | description |
| --- | --- | --- | --- |
| `--chars` | int | `200` | target description length in characters; a guideline handed to the model, not a hard limit |
| `--concurrency` | int | `1` | images in flight at once; raise it for batches, but expect HTTP 429 on a free-tier key |
| `--fail-fast` | bool | `false` | stop the batch at the first failure instead of attempting every image |
| `--files-from` | string | — | read image paths from a file, one per line ("-" for stdin) |
| `--force-jpeg` | bool | `false` | re-encode to JPEG even when the original would have been accepted as is |
| `--format` | string | `text` | output format: text (the description only), json, jsonl (one record per image) |
| `--language` | string | `ja` | language to describe the image in (ja, en, ... or a language name) |
| `--max-bytes` | string | `4MiB` | ceiling for the image actually sent; base64 adds about a third on top of this |
| `--max-dimension` | int | `2048` | cap on the longest side in pixels; 0 leaves the resolution alone |
| `--max-output-tokens` | int | `0` | cap the answer length in tokens; 0 leaves it to the model |
| `--min-dimension` | int | `320` | the ladder fails rather than shrinking below this |
| `--model` | string | — | model: the alias pro, flash or flash-lite, or a concrete id such as gemini-3.1-flash-lite (default: flash) |
| `--prompt` | string | — | extra instructions appended to the built-in prompt |
| `--prompt-file` | string | — | read the extra instructions from a file ("-" for stdin) |
| `--quality` | int | `85` | JPEG quality of the first re-encode attempt |
| `--replace-prompt` | bool | `false` | use --prompt/--prompt-file as the whole prompt instead of adding to the built-in one |
| `--temperature` | float64 | `0.2` | sampling temperature; low keeps index entries repeatable |
| `--thinking-budget` | int | `0` | Gemini 2.x only: thinking token budget, sent only when the flag is given; 0 switches thinking off and cuts the bill |
| `--thinking-level` | string | — | Gemini 3.x only: thinking level, low or high; low cuts the bill on a batch |
