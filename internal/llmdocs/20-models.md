# Models, aliases and cost

## Three aliases, resolved from the live model list

`--model` takes either a tier alias or a concrete model id.

| Alias | Means | Use for |
| --- | --- | --- |
| `pro` | newest stable `gemini-<version>-pro` | hard images: dense documents, diagrams that need reasoning |
| `flash` | newest stable `gemini-<version>-flash` | **the default.** Everything ordinary |
| `flash-lite` | newest stable `gemini-<version>-flash-lite` | bulk indexing, where volume matters more than nuance |

Aliases are resolved by listing the models the key can actually see and picking
the highest version of that tier. Google ships new Gemini versions faster than
this CLI is released, so a table baked into the binary would be wrong within
months.

**Only plain released names qualify.** `gemini-3.6-flash` is a candidate;
`gemini-3-flash-preview`, `gemini-2.5-flash-image`, `gemini-3.1-flash-tts-preview`
and `gemini-flash-latest` are not. This is also what keeps `gemini-3.5-flash-lite`
out of the `flash` tier, which a substring match would get wrong.

Versions compare numerically, component by component: `3.10` beats `3.9`, and
`3` beats `2.5`.

```
$ gemini-image-recognize models resolve
pro         gemini-2.5-pro               (cache, 3h0m0s old)
flash       gemini-3.6-flash             (cache, 3h0m0s old)
flash-lite  gemini-3.5-flash-lite        (cache, 3h0m0s old)
```

A tier with no stable model — at the time of writing, `pro` on some keys, where
only `gemini-3.1-pro-preview` exists — falls back to a built-in id and prints a
warning saying so.

## The cache

The resolution is written to `~/.config/gemini-image-recognize/cache/models.json`
and reused for `--model-cache-ttl`, 24 hours by default. A batch of a thousand
images pays for one model listing, not a thousand.

| Situation | What happens |
| --- | --- |
| cache fresh | used, `source: cache` |
| cache older than the TTL | refetched, `source: api` |
| `--refresh-models` | refetched regardless |
| fetch failed, cache exists | the stale cache is used, `source: stale-cache`, with a warning |
| fetch failed, no cache | built-in ids, `source: fallback`, with a warning |
| the endpoint changed | the cache is ignored — it records which `api_base` it was built against |

`models clear-cache` deletes it. `models resolve --format json` reports the
source and the fetch time, which is how a script can tell a fresh answer from an
old one.

## Pinning

Pass a concrete id and no lookup happens at all:

```bash
gemini-image-recognize recognize photo.jpg --model gemini-3.1-flash-lite
```

**Pin the model for any corpus that has to stay comparable.** An index built
with `flash` in March and topped up with `flash` in June is an index built with
two different models. Record the model with each entry: `--format json` and
`jsonl` both report `.model`, and the value is what the API said it actually
used, not what was asked for.

The name is passed through untouched, so a model released this morning works
from a binary built last month. An id that does not exist comes back as an HTTP
404 from the API rather than a local error.

## Thinking, and the bill

Gemini models reason before answering, and those tokens are billed. For a
one-line index entry the thinking usually costs several times the answer:
`thoughts_tokens` of 475 against `output_tokens` of 78 is typical.

**The two generations take different flags, and sending the wrong one is an HTTP
400:**

| Model | Flag | Effect |
| --- | --- | --- |
| Gemini 2.x | `--thinking-budget 0` | switches thinking off entirely |
| Gemini 3.x | `--thinking-level low` | the cheapest thinking that generation offers |

Neither is sent unless the flag is given, so the default is whatever the model
does on its own. Check `.usage` in the JSON output before and after: on a large
batch this is the single biggest lever on cost, followed by `--model flash-lite`
and `--max-dimension`.

Other levers:

- `--max-output-tokens` caps the answer. Set it too low and the model spends its
  budget thinking and returns nothing — which the CLI reports as
  `hit maxOutputTokens before writing any answer` rather than as an empty
  description.
- `--temperature` defaults to `0.2`. Low keeps repeat runs of the same image
  close to each other, which matters for an index; raise it only if descriptions
  feel formulaic.
