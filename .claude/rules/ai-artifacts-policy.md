# Generated artifacts — do not hand-edit

| Generated file | Source of truth |
| --- | --- |
| `internal/llmdocs/90-commands.md` | the cobra command definitions in `cmd/*.go`, rendered by `internal/gen-llmdocs` |

Hand-written and safe to edit:

- `internal/llmdocs/00-guide.md` — ground rules, credential model, workflows,
  failure modes
- `internal/llmdocs/10-pipeline.md` — the resize ladder and format handling
- `internal/llmdocs/20-models.md` — aliases, the resolution cache, cost levers
- `internal/llmdocs/30-batch.md` — batch indexing
- `plugins/gemini-image-recognize-cli/skills/*/SKILL.md`
- `context7.json`

Editing a generated file is always wrong: the next `go generate ./...`
overwrites it, and CI fails on the stale diff in the meantime. To improve the
catalog, improve the command's `Short` / `Long` / `Example` instead.

Regenerate with `/regen-ai`, or `go generate ./... && go test ./...`.
