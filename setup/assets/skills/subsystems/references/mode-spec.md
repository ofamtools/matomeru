# Mode: `spec` — Canonical Master Spec for One Subsystem

Use when locking the exact contract, structs, Tier 2 concepts, adapter registry, and deterministic AST gates for ONE subsystem before building.

## Steps
1. **Audit current reality for this subsystem** (line-cited files, call chain, pain points `P1..Pn`).
2. **Design the 3-Tier API:**
   - **Tier 1:** `subsystems/<name>/<name>.go` (package-as-namespace entry struct, `New(...)`, 1–3 lifecycle verbs) + `named.go` (`values.Named[T]` catalog + 1-line package shorthand).
   - **Tier 2:** Intermediate sealed concepts/coordinators bridging values to high-level orchestration.
   - **Tier 3:** Pure stdlib value objects in `subsystems/values/`.
3. **External Systems Boundary (`ext/` or `lib/`):**
   - Identify every external library, driver, or side-effecting service (DB, Redis, terminal/PTY, background jobs, third-party APIs, OS exec) and place its thin driver wrapper under `ext/<service>/` — imported ONLY deep inside this subsystem's private engine, never by everyday callers or other subsystems.
4. **One Adapter Registry (Zero Hardcoded Switches):**
   - Built-ins, JSON configs, user extensions, and MCP tools all register through ONE registry (`Adapters.ByKey`).
5. **100% Surface Coverage Audit & Retire Ledger:**
   - Cross-check every legacy file in this domain; explicitly mark what is replaced vs intentionally not carried over.
6. **Specify Deterministic Enforcement Gates:**
   - `TestSubsystemLayout`, `TestUIValuesPure`, `TestEntryPointPurity`, `TestEnginesSealed`, `TestStatefulAggregatesEncapsulated`, `TestNoCrossTypeFieldAccess`, `TestSubsystemsCleanRoom`, `TestExtBoundary`, `TestSubsystemsMaxComplexity` (`<= 12`).
6. **Optional Blind Bake-Off:** for high-stakes subsystems, spawn 2–3 isolated workers on the same compact brief, then synthesize the best structures into ONE canonical Master Spec.
7. **Deliverable:**
   - Emit ONE Markdown Master Spec with 3 real 10-line caller examples and 3–5 incremental slices ready for `subsystems build`.
