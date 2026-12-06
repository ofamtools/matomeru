---
name: subsystem-build
description: Executes the clean-room build, parallel multi-agent implementation, strict encapsulation audit, live prototype wiring, and strangler-fig migration of subsystems specified by subsystem-spec. Use when turning a locked subsystem spec into working, tested, AST-guarded code.
---

# subsystem-build

Use this skill after `subsystem-discovery` (map the whole codebase) and `subsystem-spec` (lock the canonical API & aggregate contracts) to build, verify, and migrate subsystems cleanly inside an existing repo without legacy taint.

## Non-Negotiable Architecture Rules

1. **Clean-Room Firewall from Day 1:** Add `subsystems/` inside the existing repo (preserving real schemas, configs, SQLite store, and regression tests) with explicit `deps_test.go` policies forbidding `subsystems/...` from importing legacy `app/`, `views/`, or `mcpui/`.
2. **Aggregate-Centered High-Level Facades (ETL Principle):** Each `subsystems/<name>.go` exposes **only 1–3 high-level lifecycle methods** (1-to-3 statement delegation). Every mid-to-low-level operation lives on the returned Aggregate or Result Object.
3. **Strict Encapsulation (Zero Exported Fields on Stateful Objects):**
   - Every stateful aggregate and result object (`Record`, `RecordSet`, `SaveResult`, `Catalog`, `NounProfile`, `Evaluation`, `ActionRun`, `ResponderChain`, `Chord`, `RunState`, `Nav`, `Layout`, `HintManager`, `TextInput`, `Region`, `Page`, `Screen`, `Frame`, `ViewTree`, plus all Facades and Engines) MUST have **zero exported struct fields**.
   - Every object interacts with other objects **only through methods/functions**, manages **only its own internal data**, and is the **only** thing managing its own internal data.
   - Plain flat input/spec DTOs (`Ref`, `KeyEvent`, `Route`, `QuerySpec`, `BindingRule`, `VerbSpec`, `Size`) remain flat data descriptors.
4. **Flat Peer Subsystems:** Implementation packages (`subsystems/<name>/`) NEVER import each other directly; cross-subsystem contracts flow through `subsystems/values/` (100% pure stdlib) and tiny peer bridge packages (like `subsystems/viewtree/`).
5. **Constitutional Laws (Zero Exceptions):** Zero hidden/omitted props, zero color literals, instances in data (JSON bindings/verbs/pages/routes), `< 1,000` lines per non-test file, cyclomatic complexity `<= 12`, domain filenames only.

---

## Phase 0 — Foundation Contract & Firewall (Orchestrator / Neon)

1. Create an isolated feature worktree & branch (`feat/<subsystem-or-prototype>`) and a tracked Matomeru lane claiming `$MTM_PANE_ID`.
2. Write the shared pure contract package (`subsystems/values/*.go`, stdlib only) with **all stateful aggregates sealed from line 1** (unexported fields + constructors + pure methods) and any peer bridge (`subsystems/viewtree/`).
3. Add explicit clean-room package policies to `deps_test.go`.
4. Verify `gofmt`, `go test ./subsystems/...`, and `TestDependencyBoundaries` pass, then commit the **Foundation SHA**.

---

## Phase 1 — Parallel Disjoint Worker Fan-Out (Conserve Neon!)

Spawn one non-Gemini external worker (`claude-fable` / `claude-opus`, then `codex-sol` / `codex-astra`) per subsystem via `mtm pane spawn`:

- Give each worker its **own child git worktree** branched from the Foundation SHA and its **own child lane** under the root lane.
- Assign **strictly disjoint file ownership** (`subsystems/<name>/*` + `subsystems/<name>.go`); forbid touching `subsystems/values/*` or `deps_test.go`.
- Wire `--on-done-notify $MTM_PANE_ID` and wait reactively (`mtm agent wait`) — never poll.
- Require every worker to pass `gofmt`, `go test ./subsystems/...`, and root hygiene gates before committing locally (no pushing, no `gh pr create`).

---

## Phase 2 — Neon Review, Encapsulation Audit & Merge

Before merging any worker branch into the feature worktree:

1. **Facade check:** Confirm `subsystems/<name>.go` has only 1–3 high-level methods, each <=3 statements, zero business logic.
2. **Encapsulation audit:** Confirm zero external field reads/writes on stateful aggregates, zero cross-object internal mutations, zero unexported same-package shortcuts (e.g., never touching `facade.engine` from another file in `package subsystems`).
3. **Hygiene check:** Confirm `< 1,000` lines/file (`TestNoGodFiles`), complexity `<= 12`, zero color literals, zero hidden props, instances in JSON data.
4. Merge all approved worker branches, close finished worker panes, mark child lanes `done`, and delete child worktrees/branches immediately.

---

## Phase 3 — Integration Loop, Deterministic AST Guards & Live Prototype

1. Wire `subsystems/loop.go` connecting ONLY the high-level facades (`Evaluate -> Execute -> Project -> Paint -> ResourceDiff`).
2. Add `subsystems/clean_room_test.go` enforcing ALL 5 deterministic AST guards:
   - `TestSubsystemLayout`: `subsystems/<name>.go` + `subsystems/<name>/` (never `facade.go`).
   - `TestUIValuesPure`: `subsystems/values/` imports stdlib only (no `ochazuke`, `data`, `sql`, `os`, `net`).
   - `TestFacadePurity`: Exported facade methods <=3 statements.
   - `TestSubsystemsCleanRoom`: Zero imports of `app/`, `views/`, or `mcpui/`.
   - `TestStatefulAggregatesEncapsulated`: Zero exported struct fields on every stateful aggregate, result object, facade, and engine.
3. Add end-to-end SQLite integration tests (`subsystems/prototype_test.go`) exercising real records, chords, local input modes, Z-layer modal trapping, cross-kind `Follows` transitions + `ResourceDiff`, multi-step `composedOf` store workflows, and multi-surface rendering (`terminal`, `text`, `html`, `json`).
4. Wire a runnable live interactive TUI/CLI prototype (`examples/<name>/main.go`) over real Bubble Tea / `ochazuke` + `--smoke` flag and prove it works live.

---

## Phase 4 — Nested AST Code Inventory & Incremental Cutover

1. Generate a nested AST line-count inventory (`SUBSYSTEMS_INVENTORY.md` at worktree root with relative `gf`-ready links: `Subsystem -> File -> Struct/Interface -> Method/Function` with exact line counts) so the owner can review every unit in Vim.
2. Run all tests serially via `~/bin/heavy env GOWORK=off GOFLAGS=-trimpath go test ./subsystems/...` plus all root hygiene gates (`TestDependencyBoundaries`, `TestNoHiding`, `TestNoCategoryExclusion`, `TestNoColourLiterals`, `TestNoGodFiles`, `TestDomainFilenames`, `TestNoCodeDefined`, `TestActionCatalog`, `TestNoNormalBase`, `TestNoCustomModals`).
3. When migrating real app surfaces onto `subsystems/`, cut over callers one surface at a time and delete the replaced legacy files in the same wave (`principle-migrate-callers-then-delete-legacy-apis`).
