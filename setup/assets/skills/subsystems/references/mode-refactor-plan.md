# Mode: `refactor-plan` — Tier 2 Intermediate Abstraction Audit & Atomic Plan

Use (read-only) to audit an existing codebase or `subsystems/` directory and produce an atomic, step-by-step refactoring plan that extracts missing **Tier 2 Intermediate Concepts** and eliminates mixed abstraction levels.

## Steps
1. **Scan every non-test Go file in target scope** for functions >15–20 lines or doing low-level mechanics inline (cache checks, debounce/token guards, query planning, struct assembly, slice math).
2. **Emit Part 1 — Atomic Breakdown Grouped by Original Function (`Subsystem -> file.go:FuncName`):**
   - Show exact current line range & count -> target line count.
   - List ordered atomic changes:
     - `[NEW CONCEPT / MODULE]` (tagged Tier 2 or Tier 3, where it lives, what state it owns)
     - `[ADD METHOD]` (receiver, human argless-where-possible name, signature, 1-line role)
     - `[DELEGATE]` (exact replacement in the original function)
   - Include a crisp 3–8 line **After** snippet proving the refactored function reads like a checklist of delegated calls.
3. **Emit Part 2 — Complete Resulting Concept API Catalog (Grouped by Subsystem):**
   - Tag every concept **Tier 1 (Subsystem Entry)**, **Tier 2 (Intermediate Concept)**, or **Tier 3 (Atomic Value)**, listing its exclusive private state and complete atomic API.
4. **Deliverable:**
   - Write the plan as a durable Markdown report (never editing code in this mode) and ask the user which slice they want to execute via `subsystems build`.
