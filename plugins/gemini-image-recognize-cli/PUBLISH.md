# Publishing the gemini-image-recognize-cli plugin

## Before every release

1. `go generate ./...` — regenerate `internal/llmdocs/90-commands.md`, commit
   any diff.
2. `go test ./...` — includes `TestPluginSkills`, which enforces that
   `plugin.json.version` equals `PluginVersion` in `cmd/root.go` and that the
   SKILL.md frontmatter stays within the Agent Skills standard.
3. `claude plugin validate plugins/gemini-image-recognize-cli`.
4. Bump `PluginVersion` and `plugin.json.version` together, in the same commit
   as the release tag. The release workflow refuses a mismatched tag.

## Registering in the marketplace (first release only)

Add to `.claude-plugin/marketplace.json` in `ideamans/claude-public-plugins`:

```json
{
  "name": "gemini-image-recognize-cli",
  "source": {
    "source": "git-subdir",
    "url": "https://github.com/ideamans/gemini-image-recognize-cli.git",
    "path": "plugins/gemini-image-recognize-cli"
  }
}
```

Use the `marketplace-register` skill rather than hand-editing.

## Verifying the published result

```
/plugin marketplace add ideamans/claude-public-plugins
/plugin install gemini-image-recognize-cli@ideamans-plugins
/gemini-image-recognize-usage
```

Other hosts install the same files directly:

```bash
gh skill install ideamans/gemini-image-recognize-cli/plugins/gemini-image-recognize-cli/skills/gemini-image-recognize-usage --agent copilot
```
