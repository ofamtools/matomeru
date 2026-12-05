---
name: mtm-data
description: Queries and inspects Matomeru's unified record store with verified MCP payloads for `data.schemas`, `data.query` (with the global search query syntax: words, field clauses, `#tag`, related-record paths, counts; also `mtm search`), `data.get`, `data.related`, `data.task_tree`, `data.history`, `data.undo`, `data.redo`, `branch.sync`, `pr.sync`, `branch.dedupe`, `context.*` and `config.*`, plus `mtm inspect`, `mtm binding` and `mtm about`. Use when looking up records or their relations, checking what kinds and fields exist, reviewing or undoing change sets, syncing branch and pull request records, reading or curating a project's official context, or inspecting configuration, bindings and daemon status.
---

# mtm-data

Call tools with `mtm mcp call <tool> '<json>'` or the `mtm` MCP gateway; `mtm mcp tools` prints every tool spec. Every record of every kind is in one store; read `data.schemas` before guessing a field name.

## Read

| MCP tool | Arguments | Returns |
| --- | --- | --- |
| `data.schemas` | `kind` (only this kind) | kinds, fields, status columns, relation sections |
| `data.query` | see below | `{items, total, filterErr}`, plus `hits` with `q` |
| `data.get` | `kind`, `id` (required) | one record, archived or not |
| `data.related` | `kind`, `id` (required), `relation`, `direction` (`outgoing`, `incoming`, `both`; default `both`) | relations and the records at their other ends |
| `data.task_tree` | `includeArchived` | root tasks (projects) at depth 0 with subtasks |
| `data.history` | `kind`, `id` (with `kind`), `limit` (default 50) | `{changeSets, latest}` |

## Search: one query syntax everywhere

Global search in the app (`&`), `mtm search`, `mtm <noun> list --q` and `data.query` with `q` run the same engine over every noun's records (stored and served) and find the same records for the same text. Plain words match any property; clauses name any property of any noun (declared fields, the universal ones such as `starStatus`, `updatedAt`, `kind`, every relation kind), with `:` (any of), `=` (equals), `~` (contains), `<`/`>` (compare), `!` (not), `( a | b )` (or), `@sort:-updatedAt`. A newline is a space.

| Query | Finds |
| --- | --- |
| `login fix` | records with both words in any property |
| `#urgent kind:task,note` | tasks and notes tagged `urgent` (`#x` is `tag:x`) |
| `kind:task status:open priority=P1 updatedAt:7d` | open P1 tasks changed in the last 7 days (a property clause; a noun without the property never matches it) |
| `kind:note about.priority:P1` | notes about a P1 task (a related-record path: relation or ref, then the property on the record at its end) |
| `kind:task about>2 !starStatus:starred` | unstarred tasks with more than two notes about them (a count of a relation) |

```sh
mtm search '#urgent kind:task,note'                      # text table: kind, id, label, matched
mtm search 'kind:note about.priority:P1' --limit 20 --json  # {spec, hits:[{ref,title,matched,record}], total}
mtm task list --q 'status:open about>2'                  # one noun, the same engine
mtm mcp call data.query '{"q":"kind:task about.priority:P1","limit":20}'
```

`mtm search` flags: `--kinds a,b`, `--limit N` (0 the default 200, -1 every match), `--archived`, `--project ID`, `--mode substring|fuzzy|regex`, `--query search.query:ID` (run a saved query).

Saved queries are `search.query` records (`queryText`, `kinds`, `includeArchived`, `project`, `sort`, `limit`): `s` in the search picker's normal mode saves the open search; `o` on one runs it in the picker; `mtm query list`, `mtm search --query search.query:ID [more words]`, `data.query {"saved":"search.query:ID"}`. A saved query is a collection whose members are its results (read fresh), so any verb runs over them: `over: "search.query:ID"`, and a List can hold it.

`data.query` arguments, all optional:

- `q`: the query text above; the other arguments add to it (`kind` and `includeArchived` scope it, `starredOnly`, `tag`, `parent`, `sort` become clauses, `limit` and `offset` page the hits); `project` (task ID) keeps one project's records. Returns `hits` beside `items`.

- `kind` (omit for every kind), `query` (text, case-insensitive), `filterField` (field to match; omit for every field), `matchMode` (`substring`, `fuzzy`, `regex`; default `substring`), `tag`.
- `limit` (0 for all), `offset`, `sort` (a field, or `id`, `kind`, `createdAt`, `updatedAt`, `archiveStatus`, `starStatus`), `sortDesc`. `total` counts every match before `limit` and `offset`.
- `includeArchived`, `starredOnly`, `pinnedOnly`, `markedOnly`.
- `parent` (`{kind, id}`), `parentField` (default `parent`), `roots` (only records whose `parentField` is empty).

```sh
mtm mcp call data.query '{"kind":"lane","query":"skills","filterField":"title","limit":20}'
mtm mcp call data.related '{"kind":"lane","id":"<LANE_ID>","relation":"claim","direction":"outgoing"}'
```

CLI parity: `mtm search QUERY`, `mtm record list [KIND] [--q QUERY]`, `mtm <noun> list [--q QUERY] [--query Q] [--mode substring|fuzzy|regex] [--field k=v ...] [--archived] [--starred]`, `mtm <noun> get <id>`, `mtm <noun> related <id> [--rel KIND] [--direction out|in|both]`.

CLI output is readable text: a list is a table with the id first (`--columns a,b` or `--columns all` for every property), `get` prints every property as a line, a write prints one line with the record's `kind:id`. Add `--json` (or `--format json`) for JSON, for example `mtm lane list --json | jq`. `mtm mcp call` always answers JSON.

## Undo and redo

- `data.undo`: `changeSet` (required; a number from `data.history`), `to` (undo it and every later change set of the same actor), `onLater` (`keep`, `overwrite`, `refuse`; default `keep`), `by`.
- `data.redo`: `changeSet` (required; the undo's number or the change set it undid), `onLater`, `by`.
- Both return `{results: [{changeSet, kept}]}`.
- CLI: `mtm change list [--limit N]`, `mtm change show N`, `mtm undo [--change N [--to] [--on-later keep|overwrite|refuse]]`, `mtm redo [--change N]`.

## Git records

`branch.sync`, `pr.sync` and `branch.dedupe` share `repos` (array of repo name, path or ID; empty reads every repo), `dryRun`, `limit` (`pr.sync` only: pull requests per repo, default 100) and `by`. Each is one undoable, idempotent change set.

- `branch.sync`: local branches into `branch` records. CLI `mtm branch sync [--repo NAME]... [--dry-run]`.
- `pr.sync`: GitHub pull requests of every state into `pr` records. CLI `mtm pr sync [--repo NAME]... [--dry-run]`.
- `branch.dedupe`: folds worktree-folder repos' branch and pr records into the main repo and archives duplicates. CLI `mtm branch dedupe [--repo NAME]... [--dry-run]`.

## Project context

| MCP tool | Arguments |
| --- | --- |
| `context.official` | `id` (required), `official` (default true), `pinned`, `notes`, `by` |
| `context.project` | `project`, `pane`, `includeAll`, `includeMarkdown` (default true). Returns `{projectId, official, all?, worktrees, markdown?}` |
| `context.add_official` | `value` (required), `contextKind` (`url`, `pr`, `file`, `doc`, `gdoc`, `sheet`, `code`), `title`, `notes`, `pinned` (default true), `language`, `project`, `pane`, `by` |

`project` resolves from `$MTM_TASK_ID` or `$MTM_PANE_ID` when omitted. CLI: `mtm context official <id> [--off] [--notes TEXT]`, `mtm context project [--project <id>] [--all]`, `mtm context add-official <value> --project <id> [--title T] [--kind KIND] [--notes TEXT]`.

## Configuration and introspection

- `config.defaults`: `kind` (a configuration domain, or all). `config.sources`: no arguments; every domain with its default count, user override path, drop-in directory and override count. CLI: `mtm config defaults [--kind KIND] [--dir DIR] [--json]`, `mtm config sources [--json]`.
- `mtm inspect actions|bindings|modes|schemas|presentations [--json]`: the registries the app runs on.
- `mtm binding list --all [--json]`: effective key bindings, including hidden and class bindings. `--all` is a bare flag (`--all=true` also works; `--all true` is rejected).
- `mtm binding check [--json]`: validates bindings and reports errors. Run it after any bindings change.
- `mtm about [--json] [--socket PATH]`: version, daemon, storage, config and harness status.
