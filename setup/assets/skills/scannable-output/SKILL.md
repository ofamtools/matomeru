---
name: scannable-output
description: Self-check rules and bad-to-good examples for vertical scanning: short lines (~50-65 chars), one fact per bullet, narrow tables only, verdict first, and no horizontal eye travel. Use before sending any reply, report summary, decision, status update, or code review.
---

# scannable-output

The owner scans **vertically**, not left to right.
Long, dense lines force horizontal eye travel and slow reading down.
Run this check before every reply.

## Hard self-check

- **Scan vertically**
  Keep lines short (~50 to 65 chars, about 8 to 12 words).
- **One fact per line**
  Never pack three facts or parenthetical lists into one bullet.
  Split extra detail onto short indented lines.
- **Verdict first**
  Put the answer or recommendation in the first 2 lines.
- **Bold left labels**
  Open each bullet with a 1 to 3 word bold label.
  Keep the left edge predictable so the eye drops straight down.
- **Narrow tables only**
  Use at most 2 to 3 columns, with 1 to 4 words per cell.
  Never put full sentences inside table cells.
  If items need explanation, use stacked bullets instead of a table.
- **No filler or shorthand**
  No intro ("Great question"), no outro ("Let me know"), no `->` arrows.
- **Exact references**
  Put links, paths, and `kind:id` refs on their own short line or bullet.
- **Ten-line chat cap**
  Detail beyond ~10 lines goes in a linked artifact (`report-and-guide`).
- **Honest state**
  State failures, gaps, and skipped steps plainly at the top.

## 1. Horizontal density vs vertical scan

Bad (wide horizontal lines, multiple facts packed per bullet):

> - **What is inside:** Five catalog categories, four complete Matomeru catalogs mapped across all 758 actions (Problem Domain, Object Type, Product Surface, and Hybrid), concrete facade methods, and five deterministic Go AST enforcement tests.
> - **Why Catalog 4 wins:** It matches your mental model (Data and Graph, Projects and Agent Subsets, External Integrations, and UI Interaction) while keeping generic storage, query, and graph operations noun-agnostic under Constitutional Law 3.

Good (eye drops straight down, zero horizontal strain):

> **Recommend Catalog 4 (Hybrid).**
>
> **Inside the report:**
> - 5 catalog categories
> - 4 complete catalogs over all 758 actions
> - Concrete facade methods
> - 5 deterministic Go AST tests
>
> **Why Catalog 4:**
> - Matches your mental model
> - Keeps CRUD and graph ops generic (Law 3)

## 2. Verdict / Q&A

Bad:

> Great question! I checked the daemon upgrade code and it turns out that yes, it keeps your live panes running by re-executing in place and handing over PTY file descriptors, though a pane mid-write may repaint once.

Good:

> **Yes. `mtm daemon upgrade --json` keeps live panes.**
>
> - **How:** Re-execs daemon, hands off PTY descriptors.
> - **Where:** `daemon/upgrade.go:41`
> - **Caveat:** A mid-write pane may repaint once.

Also log Q&As with `data.log_qa`.

## 3. Decision / trade-offs

Bad (wide 4-column table with long prose cells):

> | Option | Cost | Risk | Removes duplication |
> | --- | --- | --- | --- |
> | B: one shared renderer | 1 day | Layout regressions; covered by stories | Yes, deletes the second path completely |

Good (narrow table, 1–3 words per cell):

> **Recommend B: shared renderer.**
>
> | Option | Cost | Duplication |
> | --- | --- | --- |
> | A: patch both | 2 h | Stays |
> | **B: shared** | 1 d | Gone |
> | C: wait | 0 | Stays |
>
> - **Decision card:** `question:<ID>`

## 4. Status / handoff

Good:

> **Ready for review; 1 test fails.**
>
> - **Commit:** `a1b2c3d` on `feat/history-rules-skills`
> - **Done:** Rules section 8 and 3 skills
> - **Failed:** `TestNoGodFiles` (`app/pages.go`, untouched)
> - **Next:** Confirm if we split `app/pages.go`

## 5. When one line is enough

Send one line. Do not pad a simple answer with headers.
