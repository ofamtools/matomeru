# Mode: `discover` — Read-Only Codebase & Subsystem Mapping

Use when the user wants to understand an existing codebase and propose clean peer subsystem boundaries before writing specs or code.

## Steps
1. **Inventory reality (zero guessing):**
   - Measure non-test LOC, file counts, largest structs/classes (type + all receiver methods), largest functions, and cyclomatic complexity across the target scope (delegate bulk scanning to read-only research subagents/workers).
2. **Trace critical user flows end to end:**
   - Cite exact `file.go:start-end` ranges for 2–4 core flows (e.g., input -> dispatch -> query -> view -> paint).
3. **Identify pain points (`P1..Pn`):**
   - God-objects, mixed abstraction levels, string-parsed IDs, hidden mutable side-tables, duplicated filters/modals, unbounded queries, scattered special cases.
4. **Propose flat peer subsystems + Tier 2 concepts:**
   - Name each peer subsystem with plain responsibility nouns (`records`, `catalog`, `actions`, `ui`, `rendering`, `registry`, `config`, `serving`, etc.).
   - Map legacy files -> owning subsystem -> what to **keep as-is** vs **replace** vs **retire/not carry over**.
5. **Deliverable:**
   - Write a concise Markdown discovery brief (with Mermaid map + narrow tables) and ask which single subsystem the user wants to `spec` next.
