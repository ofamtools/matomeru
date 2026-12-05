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

## Kind rows: how an item of each kind opens

The `kinds` object of the rule file says how `open.target` (and the context picker, `g c`, and the `open` route of a context record) opens an item of each kind. A user's `context_rules.json` replaces a kind's row whole, or adds a row for a kind of its own (a kind with a row joins the `contextKind` choices even with no rule).

```json
{
  "kinds": {
    "dir": {"open": {"command": "files.browse.open", "args": {"path": "{{path}}"}}, "description": "..."},
    "error": {"show": "text"},
    "ticket": {"open": {"command": "yank.primary"}, "description": "a user's kind: copied"}
  }
}
```

| Field | Values |
|---|---|
| `show` | `target` (default: the item's path or URL opens with the first matching handler in `handlers.json`, else the system opener), `code` (the value in the reader as a code block in the item's language), `text` (the value in the reader as text) |
| `open` | a verb and its args, run on the item in place of a handler; `{{value}}`, `{{path}}` (the path or URL a handler would get), `{{line}}` and `{{ref}}` (the context record, `kind:id`) are replaced in string args |

Bundled rows: `url`, `pr`, `issue`, `file`, `doc`, `gdoc`, `sheet`, `image`, `repo` open their target; `code` shows as code; `error` shows as text; `dir` opens Files browse at it; `command` and `commit` are copied (`yank.primary`); `branch` opens the Git actions picker on it; `ref` opens the record it names (`route.open`).

## Lists by kind

`"` (`kinds.pick`) opens the kinds menu: Pages, Open questions, Decisions needing me, Context of every kind, and one row per context kind with its count (from the value tallies, never a scan), each with a one-letter key that opens it at once. The rows are routes that need no record (`defaults/routes/access.json`, subject kind `menu`, group `access`; `route.open route=access.context.pr` opens one directly); the per-kind rows come from one template route (`"each": "context.contextKind"`) expanded over the kind's values, so a kind a user's rules add gets its row with no other change. A user's `routes.json` row with the same name (for example `access.context.pr`) replaces one generated row; a new row with `"group": "access"` adds one. Each context list is `search.global` with a preset query (`kind:context contextKind=<kind>`), narrowed to the current project first (`p` widens it); `enter` opens the item at its `open` route, which follows the kind's row.
