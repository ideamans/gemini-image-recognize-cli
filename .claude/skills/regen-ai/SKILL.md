---
name: regen-ai
description: Regenerate the embedded LLM reference and verify the result. Use after changing commands, flags, help text, or the hand-written guide chapters.
allowed-tools: Bash(go generate:*) Bash(go test:*) Bash(go build:*) Bash(git status:*) Bash(git diff:*) Read
---

# regen-ai

Bring `internal/llmdocs/` back in line with the code.

1. `git status --short` — note what is already dirty, so the regeneration diff
   can be told apart from work in progress.
2. `go generate ./...` — rewrites `90-commands.md`.
3. `go build ./... && go test ./...` — the tests include the plugin manifest and
   SKILL.md checks.
4. Report which commands or flags appeared, disappeared or changed shape. Say
   explicitly if a flag was removed or a default changed: both are breaking for
   anyone scripting against this CLI, and a changed default also needs a line in
   `00-guide.md` and in the usage skill.

This skill is Claude Code-local; it is not part of the distributed plugin.
