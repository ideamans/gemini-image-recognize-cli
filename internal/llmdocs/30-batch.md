# Batch indexing

The job this CLI was written for: turn a pile of images into rows of searchable
text.

## Two ways to run a batch, and when each is right

**One invocation per image**, from a loop or an agent skill. Simplest to resume,
simplest to attribute a failure to a file, and the form to use when something
else already owns the iteration:

```bash
gemini-image-recognize recognize "$file"
```

**One invocation for many images**, when throughput matters. Four run in flight
by default (`--concurrency`); results still come out in input order:

```bash
gemini-image-recognize recognize --format jsonl shots/*.jpg > index.jsonl
```

Beyond a few thousand files the command line runs out of room. `--files-from`
takes the list from a file or from stdin:

```bash
find images -type f \( -name '*.jpg' -o -name '*.png' \) \
  | gemini-image-recognize recognize --files-from - --format jsonl \
  > index.jsonl
```

## The output contract for a batch

`--format jsonl` writes one JSON object per line, one per input, **including the
failures**, in input order:

```json
{"path":"a.jpg","ok":true,"text":"…","model":"gemini-3.6-flash","finish_reason":"STOP",
 "usage":{"prompt_tokens":1363,"output_tokens":78,"thoughts_tokens":475,"total_tokens":1916},
 "image":{"mime_type":"image/jpeg","bytes":257001,"width":922,"height":1408,"converted":false,
          "source":{"bytes":257001,"format":"png","width":922,"height":1408},
          "steps":[{"action":"as-is","width":922,"height":1408,"bytes":257001,"accepted":true}]},
 "elapsed_ms":3729}
{"path":"b.heic","ok":false,"error":"HEIC is 8.1 MiB, over the 4.0 MiB limit, …"}
```

- **Check `.ok` before using `.text`.** A failed record has `error` and no text.
- The text output does the opposite: failed images are skipped on stdout and
  reported on stderr. That is fine for a human and wrong for a pipeline.
- The exit code is non-zero if **any** image failed, after every image has been
  attempted. `--fail-fast` stops at the first failure instead.
- `.model` is what the API reported using. Store it with the row.

## Resuming, and not paying twice

Nothing is cached between runs: the same image sent twice costs twice. Skip what
you have already done before you call:

```bash
# only the files that are not in the index yet
comm -23 <(find images -type f | sort) <(jq -r 'select(.ok) | .path' index.jsonl | sort) \
  | gemini-image-recognize recognize --files-from - --format jsonl \
  >> index.jsonl
```

Appending rather than overwriting means an interrupted run costs only what it
had not yet written.

## Rate limits

HTTP 429 is retried with exponential backoff, honouring `Retry-After`, up to
`--retries` (4 by default). What that cannot fix is a concurrency setting above
what the key allows: a free-tier key is a handful of requests per minute, and
running more in parallel than that just converts throughput into backoff.

`--concurrency` defaults to **4**, which suits a paid key. **On a free-tier key
drop it to 1** — the retries will otherwise absorb most of the time you hoped to
save. Raise it above 4 only once you know the key's quota.

## Cost, in order of effect

1. `--model flash-lite` for bulk.
2. `--thinking-level low` (Gemini 3.x) or `--thinking-budget 0` (Gemini 2.x) —
   see `20-models.md`. Often the largest single saving.
3. `--max-dimension`: input tokens scale with pixels. 1024 is enough for photos;
   keep 2048 or more only where small text matters.
4. `--chars`: shorter targets mean fewer output tokens.

Measure rather than guess — sum `.usage.total_tokens` from a sample of twenty
before committing to twenty thousand.

## Writing entries an index can actually search

- **Keep the prompt identical across the corpus.** Entries written to different
  instructions do not rank against each other sensibly. If you change `--prompt`
  or `--chars`, re-run the whole corpus rather than mixing.
- **Store the path, the text, the model and the run date.** When a description
  turns out to be wrong, the model id is the first thing you will want.
- `--language` decides the language of the description, not of the transcribed
  text: text visible in the image is transcribed verbatim in whatever language
  it is written in.
- The default prompt already avoids opening phrases like "This image shows",
  which otherwise dominate a corpus and drag every search result together.
