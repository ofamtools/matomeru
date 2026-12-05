---
name: mtm-graph-map
description: Inspects and builds interconnected Markdown and Mermaid maps of the Matomeru record graph across `task`, `turn`, `lane`, `pane`, `document`, `ui.page`, `question`, `pr`, `repo`, `branch`, `worktree`, `remote`, `service` and `context` records, using `mtm map`, `data.map` and `data.related`, with bidirectional linking rules and a zero-orphan checklist. Use when asked what is connected to a task or lane, when asked for a map, history or overview of a piece of work, when handing work off, and before ending a turn to check that everything made is linked.
---

# mtm-graph-map

Every piece of work is a graph anchored on a task. The daemon records what it can observe (panes, turns, hooks); you record what it cannot infer. A map makes the graph readable; the checklist keeps it whole.

## The nouns and how they connect

| Noun | What it is | Links to |
| --- | --- | --- |
| `task` | The owner's unit of work; the anchor | everything below |
| `lane` | A piece of agent work | `task` (`track`), parent `lane`, `pane` (`claim`), `document` (`plan`), `branch`, `pr` |
| `turn` | One prompt and its response in a pane | `pane`, `task`, `lane`, and what it spawned (`spawnedBy`) |
| `pane` | A live terminal or agent session | `task`, `lane`, `worktree` |
| `document` / `ui.page` | Reports, specs, guides, dossiers | `task`, `lane`, `turn` |
| `question` | A decision (`ui.ask`) or Q&A (`data.log_qa`) | `task`, `pane`, `turn` |
| `repo` / `remote` / `branch` / `worktree` / `pr` | Where the code is | each other, `lane`, `task` |
| `service` | A process you started (`url`, `port`, `pid`) | `pane`, `task`, `worktree` |
| `context` | A URL, PR ref, path or snippet | `task`, `pane`, the record it came from |

`mtm mcp call data.schemas '{}'` lists the kinds and fields the running build has. `turn`, `service`, `remote` and `mtm map` / `data.map` arrive with the History Tracking release; on a build without them, use `data.related` and say in the map which kinds were not available.

## Inspect

```sh
mtm map task:<TASK_ID>                      # the neighbourhood as Markdown + Mermaid   (flags: mtm map --help)
mtm mcp call data.map '{"kind":"task","id":"<TASK_ID>"}'
mtm <noun> related <ID> [--rel KIND] [--direction out|in|both]
mtm mcp call data.related '{"kind":"lane","id":"<LANE_ID>","direction":"both"}'
mtm mcp call data.task_tree '{"id":"<TASK_ID>"}'
```

Walk outwards from the task: its lanes, then each lane's panes, documents, branch and PR, then each pane's turns and services. Use a small program over `--json` output for more than a handful of records; do not read large listings by eye.

## Build a map

Save the map as a `document` linked to the task (see the `report-and-guide` skill), one section per noun and one diagram for the whole.

````markdown
# Map: <task title> (task:<ID>)

```mermaid
flowchart TD
  T[task:2fd9 Daily] --> L1[lane:63f6 H1 rules + skills]
  T --> L2[lane:d12d H2 turn noun]
  L1 --> P1[pane:6de7 claude-fable]
  L1 --> D1[document:e51c Spec H1]
  L1 --> B1[branch feat/history-rules-skills]
  B1 --> PR1[pr ofamtools/matomeru#160]
  P1 --> S1[service :8080 docs preview]
  L1 --> Q1[question: skill names?]
```

## Lanes

| Lane | Status | Pane | Branch / PR | Dossier |
| --- | --- | --- | --- | --- |
| `lane:63f6` H1 | review | `pane:6de7` | `feat/history-rules-skills` | `document:e51c` |

## Documents and pages
## Decisions and Q&A
## Code (repo, remote, branch, worktree, PR)
## Services
## Context
## Orphans and gaps
````

Map rules:

- **Node label:** `kind:short-id title`, so each node can be looked up.
- **Edge direction:** from the owner to the owned (task to lane, lane to pane); label an edge only when the relation is not obvious.
- **Size:** at most about 25 nodes in one diagram; split by lane beyond that and link the maps to each other.
- **Truth:** draw only relations that are in the store. A link that should exist and does not goes under "Orphans and gaps"; then fix it.

## Bidirectional linking rules

A relation is stored once and read from both ends (`--direction both`). "Linked both ways" means each record reaches its anchor **and** the anchor reaches it:

- **Up:** every record you make reaches a `task`, directly or through its lane.
- **Down:** the task's or lane's `related` output lists the record.
- **Sideways:** an artifact names its source. A document made in a turn links to that turn, a context item to the record it was found in, a PR to its branch and lane.
- **In the text too:** an artifact's header line carries `task:<ID>` and `lane:<ID>`, and the lane summary names its dossier, branch and SHA, so the link survives an export.

```sh
mtm lane relate <LANE_ID> track task:<TASK_ID>
mtm lane relate <LANE_ID> claim pane:$MTM_PANE_ID
mtm lane relate <LANE_ID> plan document:<DOC_ID>
mtm mcp call data.relate '{"from":"document:<DOC_ID>","relation":"about","to":"task:<TASK_ID>"}'
mtm mcp call data.add_context '{"value":"owner/repo#123","contextKind":"pr","title":"<what it is>"}'
mtm service create --field name="docs preview" --field url=http://localhost:8080 --field port=8080 --field pid=<PID>   # check flags: mtm service --help
```

## Zero-orphan checklist

Run this before ending a turn or handing off.

- [ ] **Lane:** has a task (`track`), a project, a claimed pane, a true `laneStatus` and a summary.
- [ ] **Pane:** every pane you spawned is related to its task and lane.
- [ ] **Documents and pages:** each is linked to its lane or task, and to its turn where one exists.
- [ ] **Decisions and Q&A:** each decision you needed was posed with `ui.ask`; each informational question was logged with `data.log_qa`.
- [ ] **Code:** the branch and worktree are on the lane; the PR, once open, is a `pr` record or a `context` item.
- [ ] **Services:** each process you started and left running has a `service` record with `url`, `port` and `pid`; each one you stopped is marked stopped.
- [ ] **Context:** each URL, path or reference the next reader needs is a `context` item, not only in scrollback.
- [ ] **Check:** `related` on the task and on each lane lists everything above, and nothing you made is missing.
