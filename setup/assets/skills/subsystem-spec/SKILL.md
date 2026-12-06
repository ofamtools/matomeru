---
name: subsystem-spec
description: Repeatable playbook to design and seal ONE subsystem (in ochazuke or matomeru) around high-level data structs, closed methods, an adapter registry, and encapsulated low-level internals. Use whenever auditing and specifying a subsystem so callers never touch raw data or OS/engine plumbing directly.
---

# subsystem-spec

Use this skill to cut through abstraction bloat and produce **one canonical Master Spec** for a single subsystem in `ochazuke` or `matomeru`.
Always apply this to **`ochazuke` subsystems first** so `matomeru` becomes a thin caller over clean high-level structs.
Always deliver the spec as a linked Markdown artifact (`report-and-guide`), open it with `mtm web open`, and summarize vertically (`scannable-output`).

## Execution & Multi-Model Orchestration (Conserve Neon!)

**Reserve Neon (Antigravity / Gemini) strictly for reasoning, architectural critique, and final synthesis.**
Never spend Neon tokens on bulk file scanning, repetitive inventories, or routine first-draft writing.

### 1. Worker Dispatch (Check `mtm` First, Then Local CLI)
1. **Check if `mtm` is available** (`command -v mtm` and active daemon/pane `$MTM_PANE_ID`):
   - **If available:** Spawn non-Gemini worker panes with `mtm pane spawn` wired to `project`, `task`, `lane`, `cwd`, `prompt`, and `--on-done-notify $MTM_PANE_ID`.
   - **If unavailable:** Spawn non-Gemini background jobs directly via local CLI — **prefer `omp` first**, then `claude` (`claude-fable` / `claude-opus`), then `codex` (`codex-sol` / `codex-astra`).
2. **Always use non-Gemini models** for research, repetitive audits, and competing spec drafts.

### 2. Three-Stage Pipeline (Fast, Token-Lean, Blind Comparison)
- **Stage A — Parallel Research Pack (1–2 non-Gemini workers):**
  Split Step 1 into focused parallel jobs (e.g., Worker 1: package/struct/API inventory; Worker 2: line-cited call-chain trace + pain points + surface list).
  Output **one compact Research Brief** (`<brief>.md`) so downstream models read minimal tokens instead of rescanning the whole repo.
- **Stage B — Blind Multi-Model Spec Bake-Off (2–3 non-Gemini models in parallel):**
  Spawn 2–3 distinct non-Gemini models (e.g. `omp`, `claude-fable`/`claude-opus`, `codex-sol`/`codex-astra`) to each independently design the subsystem spec from the **same compact Research Brief**.
  **Hard anti-copying isolation rules:**
  - Give each model its own unique output path (e.g. `<tmp-or-scratch>/spec-model-a.md`, `spec-model-b.md`, `spec-model-c.md`).
  - **NEVER** tell any model the paths, panes, or existence of the other models' specs.
  - Instruct each model to read ONLY the Research Brief (plus targeted source lookups if needed) and write ONLY to its assigned path.
- **Stage C — Neon Reasoning & Synthesis:**
  Neon reads the compact Research Brief + all blind specs side by side, critiques weak abstractions and special cases, grafts the best structs/equations/boundaries from each model, verifies 100% surface coverage (Step 6), and writes the **one canonical Master Spec** (including a narrow comparison note of what each model contributed).

## The North Star (Never Violate)

> **Developers work only with simple, high-level data structs so that when handed to low-level systems, those systems have everything they need to do their job.**

- **High-level surface:** Clean domain structs (`Record`, `Field`, `RecordSet`, `Nav`, `Pane`, `Route`, `Page`, `Screen`, `Evaluation`, `ActionRun`). Never raw `map[string]any`, string-parsed IDs, hidden side-tables, or manual tree/SQL/OS plumbing.
- **Strict Encapsulation (Zero Exported Fields on Stateful Objects):** Every stateful aggregate and result object has **zero exported fields** — it interacts with other objects **only through methods/functions**, manages **only its own internal data**, and is the **only** thing that manages its own internal data. (Plain flat input/spec DTOs like `Ref`, `KeyEvent`, `Route`, `QuerySpec`, `Size` stay flat data descriptors.)
- **Aggregate-Centered High-Level Facades (ETL Principle):** Each subsystem facade (`subsystems/<name>.go`) exposes **only 1–3 high-level lifecycle verbs** (`Load`/`Query`/`Create`, `ForNoun`/`Open`, `Evaluate`/`Execute`/`Cancel`, `Open`/`Mount`/`Project`, `Paint`). Every mid-to-low-level operation lives on the returned Aggregate or Result Object — never on the facade.
- **Object-Owned Capabilities & Z-Index Trapping:** Interactive objects implement `Capable` (owning their own `LocalMode` and live `Capabilities()`, omitting unavailable methods like `list.down` at bottom). Highest `Z` layer always owns focus and traps input; non-interactive notifications (`Toast`) render outside `Z`.
- **Closure under high-level methods:** Calling methods on a high-level struct yields **other high-level structs with the exact same properties** (e.g. `panes.Related("decision", "answer")` returns `RecordSet`; `nav.GroupBy("pane")` returns `Nav`; `screen.Push(modal)` returns `Screen`).
- **Sealed boundary:** Nothing outside the subsystem ever touches its underlying data, files, sockets, PTYs, or widget state by hand.

---

## Step 1 — Audit Reality First (Line-Cited, Zero Guessing)

Before designing anything, inspect the real codebase:

1. **Inventory every file & line count** touching this subsystem today (`views/`, `app/`, `data/`, `ochazuke/ui/`, etc.).
2. **Trace the exact current call chain** from input through processing, side effects, and output — citing real `file.go:start-end` ranges.
3. **List every concrete pain point today** (`P1..Pn`), looking specifically for:
   - String-parsed routing or focus IDs (`strings.CutPrefix(...)`)
   - Hidden mutable side-tables populated as render side effects
   - Multiple overlapping controller state maps that must be cleared manually
   - Pre-nested hardcoded trees/groups in Go (cannot pivot, rename, or export live)
   - Giant type `if` chains or section `switch` statements
   - Post-render mutation passes over built structures
   - Conflated packages (e.g. `mcpui` mixing protocol server, dispatch, and UI building)
   - Scattered raw `os.*`, `sql`, `exec`, or `map[string]any` leaks across callers

---

## Step 2 — Cut Through BS & Enforce Clean Boundaries

Apply these boundary cuts ruthlessly before writing any struct:

- **Flat peers only:** Every subsystem lives at `subsystems/<name>.go` (the 1-line facade, **never** `facade.go`) alongside `subsystems/<name>/*`. Zero nested subsystems.
- **Separate mixed responsibilities:**
  - Protocol servers (`serving`) ≠ request dispatch (`requests`) ≠ UI object building (`ui`) ≠ screen painting (`rendering`).
  - Addressed `Receiver` + `Inbox` (`messaging`) ≠ transient alerts (`notifications`) ≠ callbacks.
- **Language matters:** Pick plain, exact responsibility names (`action_handling`/`requests`, `records`, `ui`, `rendering`, `serving`, `messaging`, `filesystem`, `config`, `notifications`). Reject invented jargon.
- **Defer low-level plumbing** (SQLite, disk, sockets) when designing high-level subsystems — unless the subsystem *is* that sealed boundary (like `filesystem`).
- **`ochazuke` first:** Ask which high-level structs and primitives belong in `ochazuke` so `matomeru` stays thin.

---

## Step 3 — Design Minimal High-Level Structs & Pure Equations

Keep abstraction levels to the **absolute minimum** (2 to 3 levels max):

1. **One unified struct per concept:** Never split `Prop` vs `PropValue`, and never multiply types across visual forms (`PropBadge`, `PropRow`, `PropCell`, `HintRow`). Generic visual components accept plugged-in data slots.
2. **Flat 1-D data inputs:** Pass 1-D arrays of value objects (`RecordSet`, `[]NavItem`), never pre-nested group trees. Define a group as literally `(Label, Items)` so grouping, relabeling, relation hops, and JSON export work live.
3. **Multi-hop closure where graphs exist:** Support variadic/chained traversal (`pane.Related("decision", "answer") == pane.Related("decision").Related("answer")`) while preserving hop ancestry for later grouping.
4. **Hide mechanics inside high-level methods:** Write views and workflows as **pure, crust-free equations** with zero plumbing leaked to callers:
   - `HintManager + Field = HintLabel` (`NextHint()` stays private inside `LabelFor`)
   - `Nav + Pane = NavPane`
   - `[]NavItem + NavSpec = GroupedView`
   - `Viewable + Theme + Size = Frame`
5. **Explicit ephemeral state:** Pass runtime state (`ViewState`: focus, scroll, filter, selection, tweaks) in cleanly — never read hidden global maps.

---

## Step 4 — Replace Hardcoded Switches With One Adapter Registry

Never maintain both a list of hardcoded Go component types AND a separate target enum:

- Register named adapters in **one registry (`Adapters.ByKey`)** inside `subsystems/<name>/registry.go`.
- Built-in views/ops, JSON configs, user extensions, and MCP tools all go through the **exact same facade and registry** (Constitutional Law #3).
- Expose a tiny shared output contract (e.g. `Viewable` with `ToViewNode() ViewNode`) returned by 2–3 clean entry methods (`record.View(name)`, `set.View(name)`, `ui.Resolve(route)`).
- Keep the facade (`subsystems/<name>.go`) strictly 1-line adapter lookup + delegation.

---

## Step 5 — Map the High-Level to Low-Level Bridge

Explicitly show how the high-level structs feed the low-level engine with zero caller glue:

- What low-level primitives they compile into (e.g. `ochazuke`'s 20 `ViewNode` kinds + `Facts` + `ContextChain` + focus/scroll anchors).
- Confirm the low-level consumer accepts **either** the high-level contract (`Viewable`) **or** the low-level primitive (`ViewNode`) seamlessly.
- Show 2–3 short, real-world Go usage examples (10 lines each) proving callers stay 100% at the high level.

---

## Step 6 — Run the Brutally Honest 100% Coverage Gap Audit

Never declare a spec "complete" without checking **every real file** in the repo that touches this domain:

- Cross-check all existing files in the repo against your structs and adapters.
- Explicitly list every uncovered surface (e.g., app chrome/shell, non-record inputs like `FileDiff`/`Inbox`, micro-widgets, rich composers, selection/folding, live tweaks).
- Either fold each missing piece into the spec or assign it explicitly to its owning peer subsystem.

---

## Step 7 — Emit One Canonical Master Spec & Enforcement Gates

Write **ONE single-source-of-truth Markdown spec** to `~/hub/o-plans/docs/<YYYY-MM-DD>-<repo>-<subsystem>-master-spec.md`:

1. **Section 0 — North Star Goal**
2. **Section 1 — Current System Trace & Pain Points (`P1..Pn`, line-cited + Mermaid)**
3. **Section 2 — End-to-End Target Flow (Mermaid)**
4. **Section 3 — Complete Go Struct Definitions & Closed Method APIs**
5. **Section 4 — Adapter Registry & Facade (`subsystems/<name>.go`)**
6. **Section 5 — High-Level to Low-Level Bridge & 3 Real Usage Examples**
7. **Section 6 — Pain-Point Resolution Matrix (`P1..Pn` mapped 1-to-1 to fixes)**
8. **Section 7 — Coverage Audit, `ochazuke` vs `matomeru` Ownership Table, Inbound/Outbound Peer Contracts & Retire/Delete Ledger**
9. **Section 8 — Folder Layout, Deterministic AST/Behavioral Tests, & 3–5 Incremental Slices (ready for `subsystem-build`)**

### Standard Deterministic Tests to Specify
- `TestSubsystemLayout`: `subsystems/<name>.go` + `subsystems/<name>/*` (never `facade.go`).
- `TestFacadePurity`: Exported facade methods only delegate in <=3 statements (high-level lifecycle verbs only).
- `TestUIValuesPure`: `subsystems/values/` imports stdlib only (never low-level engines, `os`, `net`, or `sql`).
- `TestSubsystemsCleanRoom`: Zero imports of legacy `app/`, `views/`, or `mcpui/` anywhere under `subsystems/`.
- `TestStatefulAggregatesEncapsulated`: Zero exported struct fields on every stateful aggregate/result object; callers interact strictly through methods.
- `TestLeafOnlySideEffects`: Mutations and I/O allowed only in the designated leaf layer.
- `TestNoBypassingSealedAPI`: Ratchet AST test banning direct caller access outside the subsystem's structs/facade.

---

## Step 8 — Deliver & Link (Zero Orphans)

1. Commit the spec in `~/hub` (explicit path only, through `.githooks/pre-commit`, never push `~/hub`).
2. Register in Matomeru as a linked `document` + dedicated `ui.page` (`kind: "markdown"`) attached both ways to the active `task` and `lane`.
3. Open it in the browser with `mtm web open <file>`.
4. Reply in chat with a <=10-line vertically scannable summary (`scannable-output`) + clickable links.
