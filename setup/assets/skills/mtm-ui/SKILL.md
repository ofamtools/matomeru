---
name: mtm-ui
description: Publishes agent output to the owner through Matomeru with verified MCP payloads for `ui.create_page`, `ui.update_page`, `ui.list_pages`, `ui.ask`, `data.log_qa`, `data.add_context`, `data.suggest_command` and `clipboard.*`, plus `mtm web open`. Use when an answer or report is longer than ten lines, when the owner asks an informational question, when a decision is needed from the owner, when recording a URL, PR, file or snippet as context, when giving the owner a command to run, or when sharing something through the clipboard or browser.
---

# mtm-ui

Call tools with `mtm mcp call <tool> '<json>'` or the `mtm` MCP gateway. `pane` defaults to `$MTM_PANE_ID` and `task` to the pane's task where noted. Never put secrets in a page, question, context item, command or clip.

## Pages

Any output, answer or context block over **10 lines** goes on its own page:

```sh
mtm mcp call ui.create_page '{"pane":"'"$MTM_PANE_ID"'","title":"Review report","root":{"kind":"markdown","props":{"markdown":"# Report\n..."}}}'
```

- `ui.create_page`: `title`, `root` (required); `pane`, `task`, `slug`, `id`, `pageKind` (`screen`, `questions`, `decisions`, `plan`, `response`, `custom`, `outline`, `signals`, `app`, `pane`, `template`; default `custom`), `pinned`, `baseDir` (alias `cwd`, for relative Markdown links), `routes`, `tabSetting`. Returns `{id, ref, slug, updatedAt}`.
- `root` is a ViewNode: `kind`, `id`, `title`, `props`, `children`, `ref`, `tone`, `border`, `gap`, `ratio`, `focusable`, `scope`, `traits`, `filter`, `unread`. Give a node an `id` if you will patch it later.
- `ui.update_page`: `page` (ID, or slug with `pane`), `mode` (`prepend`, `append`, `replace`, `patch`) (both required); `node` (aliases `card`, `root`), `targetId`, `title`, `baseDir`. The page becomes unread.
- `ui.list_pages`: `pane` (omit for every pane, unread first), `includeArchived`. Lists unread state and each question's answer.

## Owner Q&A

When the owner asks to know something (not to have work done), log the pair:

```sh
mtm mcp call data.log_qa '{"prompt":"<owner words, verbatim>","answer":"<structured Markdown>","pane":"'"$MTM_PANE_ID"'","page":"qa"}'
```

`data.log_qa`: `prompt`, `answer` (required); `page` (page ID or slug such as `qa` or `questions`), `details`, `pane`, `task`, `id`, `by`. Format `answer` with headings, bullets, bold labels and fenced code. Over 10 lines: publish the write-up with `ui.create_page` and keep the answer short.

## Decisions

```sh
mtm mcp call ui.ask '{"pane":"'"$MTM_PANE_ID"'","title":"Which renderer?","details":"<= 10 lines of context","choices":[{"id":"shared","label":"One shared renderer","description":"what picking it does"},{"id":"split","label":"Keep both"}]}'
```

- `ui.ask`: `title`, `details`, `choices` (each `id`, `label`, `description`), `form` (`fields`, `submitLabel`), `card`, `questions` (a batch; each item `title`, `details`, `choices`, `form`, `card`, `id`), `page` (default `questions`), `pane`, `task`, `id`. Returns `{id, ref, slug, updatedAt, cardId, cardIds?, batchId?}`.
- Give 2 to 4 choices that name what each does; not bare yes/no unless the question is literally yes/no.
- Read the answer with `ui.list_pages`.

## Context links

```sh
mtm mcp call data.add_context '{"value":"owner/repo#123","contextKind":"pr","title":"Embedded skills PR"}'
```

`data.add_context`: `value` (required: URL, PR ref `owner/repo#123`, file path or code snippet); `contextKind` (`url`, `pr`, `file`, `doc`, `gdoc`, `sheet`, `code`, `ref`, `issue`, `commit`, `branch`, `repo`, `error`, `image`, `command`, `dir`, or a kind of the user's `context_rules.json`; inferred from `value` when omitted), `title`, `source` (`prompt`, `response`, `screen`, `tool`, `curated`; default `tool`), `line`, `col`, `language`, `pane`, `task`, `id`, `by`. Deduplicates; returns `{context, relation, deduplicated}`. The parameter is `contextKind`, not `kind`.

To store everything the extraction rules find in a target, run `mtm context extract --target clipboard|KIND:ID|PATH` (or `mtm <noun> extract-context ID`; MCP `context.extract` with `target`, `pane`, `task`, `dryRun`): one context record per value, related to the target and the task; running it again adds nothing. Text output by default, `--json` for JSON.

## Commands for the owner

```sh
mtm mcp call data.suggest_command '{"title":"Run setup tests","command":"go test ./setup -count=1","cwd":"/path/to/repo","notes":"..."}'
```

`data.suggest_command`: `title`, `command` (required); `cwd`, `notes`, `scriptPath`, `pane`, `task`, `id`, `by`. CLI: `mtm cmd create --title "..." --body "..." --field k=v` (`mtm cmd` is `mtm command`).

CLI output is readable text by default; add `--json` (or `--format json`) when a program reads it. Ids are in the first column of a list or on a write's confirmation line as `kind:id` (`created command:<ID>  <title>`). `mtm mcp call` always answers JSON.

## Browser

```sh
mtm web open <file-or-dir>        # --tailscale --no-open --json --socket PATH
mtm web url <file-or-dir>         # print the URL only
```

Serves Markdown, Mermaid and any local file or directory through the running daemon.

## Shared clipboard

| MCP tool | Arguments |
| --- | --- |
| `clipboard.put` | `content` (required), `title`, `clipKind` (`text`, `path`, `url`, `code`, `ref`), `authorKind` (`owner`, `agent`; default `agent`), `fromPane`, `project`, `by` |
| `clipboard.list` | `project`, `authorKind`, `clipKind`, `limit` (default 50) |
| `clipboard.get` | `id` (required) |

CLI: `mtm clip put [content...|-] [--title T] [--kind text|path|url|code|ref] [--project ID] [--copy]`, `mtm clip list [--project ID] [--author owner|agent] [--kind KIND] [--limit N]`, `mtm clip get [<id>]`, `mtm clip copy [<id>]`.
