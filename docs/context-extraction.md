# Context extraction

What mtm finds in prompts, responses, screens, files and records (URLs, paths, PRs, issues, commits, branches, record refs, errors, commands, directories, images, code) is data: the rules in `contextitems/rules.json`, with the user's `context_rules.json` (in the config directory) laid over them. The same rules run for the screen and prompt harvest, the content hints and the `context.extract` verb.

## Rule file

```json
{
  "vars": {"nouns": "task|note|..."},
  "rules": [
    {"id": "issue.url", "kind": "issue", "matcher": "url",
     "pattern": "https?://...", "group": 0, "normalize": "trimURL", "canon": "uri",
     "reject": ["^regex$"], "lists": {"extensions": ["go"]}, "overlap": false,
     "enabled": true, "before": "url.http", "description": "...",
     "example": {"text": "fixes https://github.com/o/r/issues/7", "want": ["https://github.com/o/r/issues/7"]}}
  ]
}
```

- A user rule with a bundled rule's `id` replaces it (`"enabled": false` turns it off); a new `id` is added at the end, or before the rule `before` names.
- `{{name}}` in a pattern is filled from `vars`; `{{nouns}}` is every registered noun.
- Line rules run in file order on each line; a match is skipped where it overlaps an earlier rule's match, unless the rule sets `overlap`.
- A rule's `kind` is a context kind: the kinds of the rules join the `contextKind` choices of the context noun (`enumFrom: contextKinds` in `data/nouns/context.json`). A user adds a kind by writing a rule for it.
- Every bundled rule has an `example`; `TestRuleExamples` runs them all through the whole rule set.

## Finite sets

| Field | Values |
|---|---|
| `matcher` | `regex` (the group is the value), `url` (and it parses with a host), `path` (and it looks like a file path: lists `extensions`, `basenames`, `branchPrefixes`; `:line[:col]` fills line and col), `dirExists` (and it is a directory on disk; relative values against the base directory), `osc8` (terminal hyperlinks), `codeFence`, `codeInline` |
| `normalize` | `trimURL`, `trimPath`, `trimSlash`, `lower`, `collapseSpace` (every value is also trimmed) |
| `canon` | `value` (default: kind + value), `uri` (one key per URI whatever its kind), `path` (kind + the path without `:line:col`), `hash` (kind + a short SHA-256, for code) |

## context.extract

`context.extract {target}` runs the rules over one target and stores each value found as a context record (one per canonical key), related with the `context` relation from the target and from the task (project) in effect. Running it again adds nothing.

| Target | What is read |
|---|---|
| `clipboard` | the system clipboard |
| `kind:id` | every string property of the record (local overrides included), and a pane's captured screen |
| a file path | its first 1 MiB (a binary file gives nothing); the file becomes a `file` context record, the source of its items |
| a directory path | its entries' paths and the text of its first 64 regular files (1 MiB each, 4 MiB in all), one level only; the directory becomes a `dir` context record. Subdirectories come out as `dir` items, each extractable in turn |
| anything else | the text itself |

Reach: the palette and every record's actions (`context.extract`, the record is the target), `mtm context extract --target T` (or one positional word), `mtm <noun> extract-context ID`, and MCP `context.extract`. Text output by default, `--json` for JSON, `--dry-run` writes nothing.
