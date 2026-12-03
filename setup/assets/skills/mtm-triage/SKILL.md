---
name: mtm-triage
description: Works Matomeru's intake and agent queue with verified MCP payloads for `work.idea.*`, `work.mark_reviewed`, `refiner.*`, `triage.*`, `task.queue`, `task.flag_agent`, `task.note`, `task.thread`, `task.dispatch`, `task.rewrite`, `task.split`, `task.join` and prompt composition (`agent.profiles`, `agent.segments`, `agent.compose`). Use when refining raw tasks into proposals, approving or denying proposals, recording or evaluating signals, picking up or reporting on agent-flagged tasks, rewriting, splitting or joining tasks, or composing a dispatch prompt from segments and tags.
---

# mtm-triage

Call tools with `mtm mcp call <tool> '<json>'` or the `mtm` MCP gateway. Tasks are the owner's records: use these tools when the owner asks for triage or has flagged the task for agents; otherwise track your own work in lanes (`mtm-lanes`).

## Ideas and review marks

`work.idea.mark`, `work.idea.promote` and `work.mark_reviewed` each take `id` (one task ID) or `ids` (array).

- `work.idea.mark`: toggles tasks between idea and raw. CLI `mtm work idea mark`.
- `work.idea.promote`: creates a new raw task from each idea, keeping the source (`derived_from`). CLI `mtm work idea promote`.
- `work.mark_reviewed`: records that the owner reviewed the tasks. CLI `mtm work mark_reviewed <task-id> [task-id...]`.

## Refiner

| MCP tool | Arguments | CLI |
| --- | --- | --- |
| `refiner.run` | `sources` (raw task IDs), `project` (when `sources` is omitted) | `mtm refiner run [ID...] [--project ID]` |
| `refiner.propose` | `sources`, `items` (required) | `mtm refiner propose --json` (JSON on stdin) |
| `refiner.approve` | `items` (proposal task IDs; required) | `mtm refiner approve` |
| `refiner.approve_queue` | `items` (required), `queue` (name or ID) | `mtm refiner approve-queue ID [ID...] [--queue NAME]` |
| `refiner.leave_raw` | `sources` (required) | `mtm refiner leave-raw` |
| `refiner.deny` | `items` (required) | `mtm refiner deny` |

Each `refiner.propose` item: `title` (at most 30 words), `description`, `features` (feature concept IDs), `parent` (optional parent task ID).

```sh
mtm mcp call refiner.propose '{"sources":["<RAW_ID>"],"items":[{"title":"...","description":"..."}]}'
```

## Signals

- `triage.ingest`: records a signal and runs the owner's triage rules on it. All optional: `source` (`github`, `slack`, `ci`, `mail`), `eventKind` (`mention`, `review_request`, `failure`), `title`, `body`, `author`, `container`, `url`, `occurredAt` (RFC 3339), `task`, `by`.
- `triage.evaluate`: `signal` (ID; empty evaluates every unreviewed signal), `by`.

## Agent task queue

| MCP tool | Arguments |
| --- | --- |
| `task.queue` | `project`, `status` (`queued`, `working`, `needs_you`, `done`, `open`, `all`; default `queued`), `includeNotes`, `includeContext`, `includeProjectContext`, `promptContext`, `contextIds`. Returns `{items, count}` |
| `task.flag_agent` | `task` (default `$MTM_TASK_ID`), `status` (alias `agentStatus`: `queued`, `working`, `needs_you`, `done`, `none`), `forAgent`, `assignee`, `by` |
| `task.note` | `task`, `body` (or `title`), `attachments`, `authorKind` (`owner`, `agent`, `system`; default `agent`), `authorLabel`, `pane`, `by` |
| `task.thread` | `task`. Returns `{task, notes, attachments, context}` |
| `task.dispatch` | `project`, `status`, `prompt` (extra instructions, prepended), `includeProjectContext`, `promptContext`, `contextIds`. Returns `{prompt, count, tasks}` |

- An attachment has `path`, `kind`, `label`, `mime`, `ref` (such as `context:<id>`), `source`.
- `promptContext` is a set of marks joined with `+` (`official`, `pinned`, `starred`) or `none`.
- Picking up a task: `task.flag_agent` with `status: "working"`, report progress with `task.note`, finish with `status: "done"` or `needs_you`.

CLI: `mtm task queue [--project ID] [--status S] [--no-project-context] [--context ID,...] [--prompt-context SET] [--json]`, `mtm task flag <id> [--off] [--status S] [--assignee NAME]`, `mtm task note <id> [--title T] [--body TEXT|-] [--attach PATH]... [--author-kind K] [--author-label L]`, `mtm task thread <id>`, `mtm task dispatch [--project ID] [--pane ID] [--prompt EXTRA] [--dry-run]`.

## Rewrite, split, join

Each creates new tasks linked to their sources; a raw source is archived when `refiner.foldOriginals` is on. `pane` defaults to `$MTM_PANE_ID`.

| MCP tool | Arguments | CLI |
| --- | --- | --- |
| `task.rewrite` | `sourceID`, `title` (required), `body`, `pane`, `by` | `mtm task rewrite <source> --title TITLE [--body BODY]` |
| `task.split` | `sourceID`, `parts` (required; each `title`, `body`), `pane`, `by` | `mtm task split <source> --parts JSON` |
| `task.join` | `sourceIDs`, `title` (required), `body`, `pane`, `by` | `mtm task join <source> <source>... --title TITLE [--body BODY]` |

## Prompt composition

- `agent.profiles`: `id`, `role` (`orchestrator`, `implementer`, `reviewer`, `refiner`, `researcher`, `verifier`, `qa`, `custom`), `includeDisabled`. CLI `mtm agent profiles [--role R] [--all]`.
- `agent.segments`: `id`, `kind` (`type` or `tweak`). CLI `mtm agent segments [--kind type|tweak]`.
- `agent.compose`: `prompt`, `segment` (default: the catalog default), `tags` (tweak or type IDs, layered in order). Returns the effective profile (harness, model, reasoning), merged instructions, system prompt and final prompt; unknown tags are warnings. CLI `mtm agent compose [--segment ID] [--tag ID]... [--prompt TEXT]`.

```sh
mtm mcp call agent.compose '{"segment":"code_change","tags":["quick"],"prompt":"Fix the flaky sync test"}'
```
