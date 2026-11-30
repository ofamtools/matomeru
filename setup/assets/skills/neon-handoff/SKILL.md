---
name: neon-handoff
description: Hand work off from a Neon (Antigravity architect-reviewer) session instead of doing it yourself. Use when a Neon session is asked to implement, research, test, release or edit lanes in bulk, when the step-50 reminder fires, or when the pane's context budget turns warn or over.
---

# Neon handoff

Neon is the architect-reviewer: architecture, interface and API design, pre-PR review, pushing back on weak code, and synthesizing reports. Everything else goes to a worker, and a long Neon session moves into a fresh pane before it sprawls.

## 1. Delegate the work
Spawn a worker in a Matomeru pane, wired to the task, lane and cwd:

```sh
mtm pane spawn --harness claude-fable --project <PROJECT_ID> --task <TASK_ID> --lane <LANE_ID> \
  --cwd <WORKTREE> --title "<lane title>" --on-done-notify "$MTM_PANE_ID" \
  --prompt "<self-contained brief: goal, files, rules, done-when, checks>"
```

- Harness order: `claude-fable` / `claude-opus` first, then `codex-sol` / `codex-astra`.
- `--on-done-notify` mails you on the worker's first `agent.done` (and on every needs-input or blocked). Add `--on-done-persistent` only if you want a mail after every turn.
- Put the brief, findings and reviews in a document linked to the lane (`mtm document create` + `mtm lane relate <LANE_ID> plan document:<DOC_ID>`), not only in scrollback.
- Don't run these in a Neon session: `go test`, `gh pr`, `o-release`, `git rebase`, `scp`, bulk lane edits, or writes over 250 lines that aren't specs.

## 2. Review, don't redo
When a worker mails `review_request`, read the diff and the report, then answer with `mtm msg reply` (or `mtm msg send <pane> --kind approved|rejected`). Approve or name the exact fix. A worker opens a PR only after your `approved`.

## 3. Rotate when the budget alert fires
Your pane's nav row turns amber at `warn` and red at `over` (configured in `agent.budgets`). Then:

```sh
mtm pane rotate "$MTM_PANE_ID" --harness agy   # or another harness id
```

`pane.rotate` refreshes this pane's rolling handoff document if it is stale, marks this pane `deprecated`, and spawns a fresh pane on the same task, lane and cwd. It links the new pane to the old one (`continues`) and to the handoff document (`handoff`), and starts it with a continuation prompt naming the handoff path. A background cheap model keeps the handoff document current (`agent.autoHandoff`). To refresh it on demand, run `mtm pane handoff refresh <pane-id>`.

After rotating, stop working in the old pane: it stays readable but shows DEPRECATED.
