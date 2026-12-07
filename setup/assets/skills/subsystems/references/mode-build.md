# Mode: `build` — Clean-Room Build & Parallel Worker Execution

Use when implementing a locked spec into working, tested, AST-guarded code.

## Phases
1. **Phase 0 — Foundation & Firewall:**
   - Work in an isolated branch/worktree (`feat/<slice>`).
   - Define sealed pure stdlib contracts in `subsystems/values/`, place external/third-party/side-effect drivers (DB, Redis, PTY/terminal, job queues, external APIs, OS exec) under `ext/` (or `lib/`), and enforce clean-room `deps_test.go` policies (forbidding `subsystems/...` from importing legacy `app/`, `views/`, `mcpui/`, or sibling subsystem implementation packages, and restricting each `ext/<service>` import strictly to its single owning subsystem's deep engine).
2. **Phase 1 — Disjoint Implementation (Parallel Workers When Multi-Subsystem):**
   - Give each worker strictly disjoint file ownership (`subsystems/<name>/*`) in its own worktree/lane.
   - Follow `references/principles.md` strictly: package-as-namespace (`subsystems/<name>/<name>.go` + `named.go`), sealed internal `engine`, Tier 2 intermediates so orchestrators stay 3–8 lines, JSON instances in data.
3. **Phase 2 — Strict Review Gate (`mode-review`):**
   - Run the `architecture-reviewer` 8-point audit before merging any worker branch; push back on any exported stateful field, cross-type field read, `*Facade` name, or 20-line inline mechanic missing a Tier 2 concept.
4. **Phase 3 — Deterministic Gates & Live Proof:**
   - Run `gofmt -l`, `go vet`, `go test -race ./subsystems/...`, all root hygiene guards (`TestDependencyBoundaries`, `TestNoHiding`, `TestNoCategoryExclusion`, `TestNoColourLiterals`, `TestNoGodFiles`, `TestDomainFilenames`, `TestNoCodeDefined`, `TestActionCatalog`, `TestNoNormalBase`, `TestNoCustomModals`), and live smoke run.
5. **Deliverable:**
   - Merge approved slice, clean up child worktree/branch, push to remote if requested, and summarize changed files + verified gates.
