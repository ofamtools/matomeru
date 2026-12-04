---
name: mtm-lanes
description: Tracks agent work as Matomeru lanes with verified `mtm lane` / `mtm document` commands and MCP `lane.start`, `lane.update`, `lane.log`, `lane.attach`, `data.update` and `data.relate` payloads. Use at session start, when beginning any piece of work longer than about three minutes, when a lane's status or summary changes, when linking a dossier document, task or pane to a lane, or when grouping small fixes.
---

# mtm-lanes

Lanes are the agent's record of its work. Tasks are the owner's: never create or edit a `task` record unless the owner asks.

## Session start

```sh
echo "$MTM_PANE_ID $MTM_TASK_ID $MTM_SOCKET $MTM_MCP_URL"
```

`MTM_PANE_ID` is the pane to claim lanes with, `MTM_TASK_ID` the task they track, `MTM_SOCKET` / `MTM_MCP_URL` the daemon. Empty values mean you are not in a Matomeru pane: pass `pane` and `task` explicitly.

## Start a lane

MCP (one call creates the lane, sets its task and claims the pane; `task` defaults to `$MTM_TASK_ID`, `pane` to `$MTM_PANE_ID`):

```sh
mtm mcp call lane.start '{"title":"...","ownerWords":"<owner wording>","description":"<scope and why>","status":"running","parentLane":"<LANE_ID>"}'
```

`lane.start` arguments: `title` (required), `ownerWords`, `description`, `status`, `summary`, `task`, `parentLane`, `pane`, `repo`, `branch`, `worktree`, `baseCommit`, `headCommit`, `harness`, `agentModel`, `id`, `by`. Returns `{lane, claim}`.

CLI (the stored field is `laneStatus`; MCP calls it `status`):

```sh
mtm lane create --title "..." --field laneStatus=running --field parentLane=lane:<PARENT_ID> --field task=task:<TASK_ID>
mtm lane relate <LANE_ID> claim pane:$MTM_PANE_ID
mtm lane relate <LANE_ID> track task:<TASK_ID>
```

CLI output is readable text by default; add `--json` (or `--format json`) when a program reads it. Ids are in the first column of a list or on a write's confirmation line as `kind:id`: `mtm lane create` prints `created lane:<LANE_ID>  <title>`, `mtm document create` prints `created document:<DOC_ID>  <title>`. `mtm mcp call` always answers JSON.

Claim the pane on the root lane and on the active child lane as soon as work starts, so the pane's progress bar is live.

## Update, log, attach

```sh
mtm lane edit <LANE_ID> --field laneStatus=review --field summary="<SHA, diff stat, tests>"
mtm lane set <LANE_ID> headCommit=<SHA>
mtm lane relate <LANE_ID> <rel> <kind:id>        # unrelate takes the same three arguments
mtm lane related <LANE_ID> [--rel KIND] [--direction out|in|both]
```

`create` and `edit` take `--title`, `--body` (`-` reads stdin), repeatable `--field k=v`, `--managed`, `--format json|table`.

| MCP tool | Arguments |
| --- | --- |
| `lane.update` | `lane` (required), then any of `title`, `ownerWords`, `description`, `status`, `summary`, `task`, `parentLane`, `repo`, `branch`, `worktree`, `baseCommit`, `headCommit`, `harness`, `agentModel`, `by`. Only given fields are written. |
| `lane.log` | `lane`, `text` (required), `body`, `kind` (`milestone`, `decision`, `blocker`, `verification`, `note`; default `note`), `by` |
| `lane.attach` | `lane`, `kind`, `id` (required), `relation` (`created`, `plan`, `run`, `claim`; default by kind: document and ui.page `created`, run `run`, pane `claim`), `by` |
| `data.update` | `kind`, `id`, `fields` (required; `null` removes a field), `ifRevision`, `by` — e.g. `{"kind":"lane","id":"<ID>","fields":{"laneStatus":"done"}}` |
| `data.relate` / `data.unrelate` | `from`, `relation`, `to` (required; each end a `{kind,id}` object or `"kind:id"` string), `by` — e.g. `{"from":"lane:<ID>","relation":"plan","to":"document:<DOC_ID>"}` |

## Dossier

Every lane gets a linked Markdown dossier; keep it current.

```sh
mtm document create --title "<lane> dossier" --body "..."     # or --body - from stdin
mtm lane relate <LANE_ID> plan document:<DOC_ID>
```

MCP: `data.create_document` (`title`, `body` or `filePath`, `summary`, `task`, `pane`), then `lane.attach` with `{"lane":"<ID>","kind":"document","id":"<DOC_ID>","relation":"plan"}`.

## Status lifecycle

`planned` -> `running` -> `review` -> `merged` -> `done`, with `parked` and `cancelled` as exits.

- `running` means an agent is working on it right now in a claimed pane. When that stops, set the status and `summary` before ending the turn.
- `review` carries branch, SHA, diff stat and test summary.
- Update the parent when all its children have moved. Park or cancel a lane rather than deleting it.

## Triage

- **3-minute rule:** work that takes more than about three minutes or touches several files gets its own child lane before it starts.
- **Small Fixes:** group small unrelated fixes as child lanes under one `Small Fixes` parent lane.
- Reparent, split, merge or rename lanes freely (`parentLane`) so the tree matches the real shape of the work.
