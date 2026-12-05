---
name: report-and-guide
description: Artifact-first workflow and reusable templates for reports and guides. The full breakdown is saved as a Matomeru `document` or `ui.page` linked to the task, lane and turn, and the chat reply is a summary of at most 10 lines with a link. Use when asked for a report, audit, review, investigation, breakdown, comparison, plan, how-to, runbook, tutorial or guide.
---

# report-and-guide

Chat scrollback is not durable and is hard to find again. A report or guide lives in the store as a linked artifact; chat carries only the summary and the link.

## Workflow

1. **Write the full breakdown to a file** in your scratch folder, using a template below.
2. **Save it as an artifact** (pick one):

```sh
# A document: best for long-lived reports, specs and guides
mtm document create --title "Report: <subject>" --body "$(cat report.md)"      # prints document:<DOC_ID>

# A page: best for something the owner should see now in the pane's tabs
mtm mcp call ui.create_page '{"pane":"'"$MTM_PANE_ID"'","title":"Report: <subject>","root":{"kind":"markdown","props":{"markdown":"# Report\n..."}}}'
```

   MCP for a document: `data.create_document` with `title`, `body` or `filePath`, `summary`, `task`, `pane`.

3. **Link it** to the active task, lane and turn, so it is never an orphan:

```sh
mtm lane relate <LANE_ID> plan document:<DOC_ID>          # or MCP lane.attach {"lane","kind":"document","id","relation"}
mtm mcp call data.relate '{"from":"document:<DOC_ID>","relation":"about","to":"task:<TASK_ID>"}'
mtm mcp call data.relate '{"from":"document:<DOC_ID>","relation":"spawnedBy","to":"turn:<TURN_ID>"}'   # auto-linked by daemon when turn is active
```

4. **Reply in chat** with at most 10 lines: a first line such as "**Report saved: <verdict>.** `document:<DOC_ID>`", then 3 to 5 bold-lead bullets (verdict, main gap, decision needed). The link is the `document:<DOC_ID>` ref, the file path, or the `mtm web url <file>` URL. Never paste the full report into chat.
5. **Update, do not duplicate.** A revision edits the same artifact (`mtm document edit <DOC_ID>`, `ui.update_page`); it does not create a second one.

Never put secrets in an artifact. Keep the reply itself scannable (see the `scannable-output` skill).

## Report template

````markdown
# Report: <subject>

<date> · task:<ID> · lane:<ID> · author: <agent / model>

## Executive Summary

- **Verdict:** <one sentence: the answer or recommendation>
- **Why:** <the 2 or 3 facts that decide it>
- **Risk:** <what could make this wrong>
- **Next:** <the one action to take>

## Evidence

| # | Finding | Evidence (`path:line`, command, SHA) | Confidence |
| --- | --- | --- | --- |
| 1 | <what is true> | `daemon/upgrade.go:41` | High: read and ran it |
| 2 | <what is true> | `go test ./setup/...` output | Medium: inferred |

## Architecture

```mermaid
flowchart LR
  A[Caller] --> B[Daemon]
  B --> C[(Store)]
```

<2 to 3 lines: what the diagram shows and where the change sits.>

## File Links

| File | Why it matters |
| --- | --- |
| [setup/skills.go](setup/skills.go) | Discovers the embedded skills |

## Open Decisions

| Decision | Options | Recommendation | Posed as |
| --- | --- | --- | --- |
| <what the owner must choose> | A / B | B, because <reason> | `question:<ID>` (`ui.ask`) |
````

Every finding has a location, a command or a SHA, and says whether it was verified or inferred. Use one diagram unless a second shows something the first cannot. Each open decision is also posed with `ui.ask`, and the table links to it.

## Guide template

````markdown
# Guide: <task the reader wants done>

<date> · task:<ID> · applies to: <version / host>

## Goal

<One or two lines: what the reader will have at the end, and how long it takes.>

## Prerequisites

- [ ] <tool and version, with a command that checks it: `mtm --version`>
- [ ] <access, file or state that must exist>

## Step-by-Step

1. **<Verb the thing>.** <One line saying why.>

   ```sh
   <exact command>
   ```

   Expect: `<the output line that shows it worked>`

2. **<Next step>.** ...

## Verification

```sh
<one command that proves the whole thing works>
```

Expect: `<output>`

## Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| `<exact error text>` | <why it happens> | `<command>` |
````

Every step is an exact command followed by the output to expect; never "configure it as needed". Mark any step you could not run as untested. Record the commands for the owner with `data.suggest_command` (see the `mtm-ui` skill).
