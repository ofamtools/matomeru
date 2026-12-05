---
name: scannable-output
description: Self-check rules and bad-to-good examples that make every chat reply scannable, with the verdict first, bold-lead bullets, tables for comparisons and no filler. Use before sending any reply, and above all for an answer to a question, a decision or trade-off write-up, a status or handoff report, or a code or diff review.
---

# scannable-output

The owner reads replies at a glance, often on a narrow pane. A reply that hides its answer costs a re-read. Run this check on every reply before sending it.

## Hard self-check

| # | Rule | Fails when |
| --- | --- | --- |
| 1 | **Verdict first.** The answer, result or recommendation is in the first 2 lines. | The reply opens with background, a restatement of the request or a plan. |
| 2 | **Bold-lead bullets.** Each bullet opens with a bold label of 1 to 4 words, then the fact. | Bullets are full sentences with no label to scan. |
| 3 | **Tables for comparisons.** 3 or more items with 2 or more attributes go in a table. | Options are compared in prose or nested bullets. |
| 4 | **Short paragraphs.** No paragraph is longer than 2 to 3 lines. | A wall of prose. |
| 5 | **No filler.** No intro ("Great question", "I looked into this") and no outro ("Let me know if..."). | The first or last line could be deleted with nothing lost. |
| 6 | **Exact references.** Files as `path:line`, commits as short SHAs, records as `kind:id`, links clickable. | "the config file", "the earlier commit". |
| 7 | **Ten-line limit.** Detail beyond about 10 lines goes into a linked artifact (see the `report-and-guide` skill). | A long report pasted into chat. |
| 8 | **Honest state.** Failures, skipped steps and unknowns are stated plainly, near the top. | A failing check is buried or left out. |

Write for a reader who has not seen your work: full sentences inside each bullet, no labels you invented, no arrows or shorthand in place of words.

## 1. Verdict / Q&A

Bad:

> Great question! I looked into how the daemon handles upgrades. There are several parts to this. First, the daemon holds the live panes, so it is important that... (four more lines before the answer)

Good:

> **Yes: `mtm daemon upgrade --json` keeps live panes.** It re-execs the daemon in place and hands over the PTY file descriptors.
>
> - **Where:** `daemon/upgrade.go:41`
> - **Limit:** a pane that is mid-write may repaint once.

Also log the pair with `data.log_qa` (see the `mtm-ui` skill).

## 2. Decision / trade-offs

Bad:

> We could do A, which is fast but adds a file, or maybe B, which is cleaner although it takes longer, and there is also C, which I am not sure about...

Good:

> **Recommend B (one shared renderer):** it removes the duplicate path, for about a day more work.
>
> | Option | Cost | Risk | Removes duplication |
> | --- | --- | --- | --- |
> | A: patch both renderers | 2 h | They drift again | No |
> | **B: one shared renderer** | 1 day | Layout regressions; covered by stories | Yes |
> | C: wait for the layout rework | 0 | Bug stays for weeks | No |
>
> Posed on the Decisions page: `question:<ID>`.

Pose the decision with `ui.ask` (2 to 4 named choices); do not ask only in chat.

## 3. Status / handoff

Bad:

> I started by reading the spec, then I explored the setup directory and found the skills loader, and after that I wrote the three files and ran the tests, which mostly passed...

Good:

> **Ready for review; one test fails.** Commit `a1b2c3d` on `feat/history-rules-skills`, not pushed.
>
> - **Done:** section 8 of the rules; 3 skills; skills list in `setup/setup_test.go`.
> - **Checks:** `go test ./setup/...` passes; `TestNoGodFiles` fails on `app/pages.go` (1,004 lines; not touched by this change).
> - **Not done:** `AGENTS.md` parity; out of this lane's files.
> - **Next:** reviewer decides on the `app/pages.go` split.

Lead with the state, then done, checks, not done, next. Leave out the story of how you got there.

## 4. Code / diff review

Bad:

> Overall this looks pretty good! I have a few thoughts. In the sync file there might be an issue with how errors are handled, and you may also want to think about naming...

Good:

> **Request changes: 1 blocker, 2 minor.**
>
> | # | Severity | Where | Problem | Fix |
> | --- | --- | --- | --- | --- |
> | 1 | Blocker | `setup/sync.go:88` | The write error is dropped, so a full disk reports success. | Return the error. |
> | 2 | Minor | `setup/skills.go:40` | The glob error returns `nil` silently. | Log it once. |
> | 3 | Minor | `setup/setup_test.go:1337` | The names list is not sorted. | Sort it to match discovery. |
>
> **Verified:** `go test ./setup/...` passes on `a1b2c3d`.

One row per finding, most severe first, each with a location and a fix. Say what you ran.

## When the answer is one line

Send one line. These rules remove padding; they do not add structure to a reply that does not need it.
