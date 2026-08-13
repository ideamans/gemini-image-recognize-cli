---
paths:
  - "cmd/*.go"
  - "internal/llmdocs/[0-8]*.md"
---

# You just touched the source of the embedded LLM reference

If you changed a command, a flag, or a `Short` / `Long` / `Example`, run
`/regen-ai` before finishing so `internal/llmdocs/90-commands.md` matches. CI
regenerates it and fails on a dirty tree.

Do not edit `90-commands.md` directly.

Two things that CI cannot notice, and that make this CLI worth using:

- A new **trap** — something the Gemini API does that its documentation does not
  say — belongs in `10-pipeline.md` or `20-models.md`, and in the failure-mode
  table of `00-guide.md`.
- A change to a **default** (byte ceiling, dimension cap, model alias, output
  format) changes what an agent assumes. Update `00-guide.md`, the usage
  `SKILL.md` and the matching `context7.json` rule in the same commit.
