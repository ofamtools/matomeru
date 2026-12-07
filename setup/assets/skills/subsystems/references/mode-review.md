# Mode: `review` — Strict Read-Only Architectural Diff/PR Review

Use when reviewing uncommitted dirty changes, a specific commit, a branch, or a PR before merge.

## Steps
1. **Confirm target scope:** `dirty` (`git diff`), `commit <sha>`, `branch <base>`, or `pr <number>`.
2. **Delegate to `agents/architecture-reviewer.md`** (strictly read-only — never edits files, recommended top reasoning model).
3. **Run the 9-Point Audit:**
   1. Open-Closed extension (newly added types/adapters/JSON vs modified existing function bodies)
   2. Zero cross-type field access & sole state ownership (zero exported stateful fields)
   3. Complete, human-named, argless-where-possible atomic APIs
   4. One universal concept struct (zero `*Request`/`*Response` variants, `nil` instead of `Unpaged bool`)
   5. High-level concept parameters on entry points
   6. Law of Demeter & free single-hop delegation
   7. Package-as-Namespace entry points (`1–3` verbs, zero `*Facade`) & Tier-2 Intermediate Concepts (flag 15+ line inline mechanics)
   8. External systems & side-effect boundary (`ext/` / `lib/` imported ONLY deep inside its owning subsystem — never directly by app/feature/sibling code)
   9. Constitutional Laws & mechanical hygiene (`< 1,000` LOC, complexity `<= 12`, zero hiding/category guards/color literals, instances in JSON)
4. **Deliverable:**
   - Vertically scannable verdict (`APPROVE`, `APPROVE WITH SUGGESTIONS`, or `REQUEST CHANGES`), diff profile (`+X/-Y`, added vs modified), `BLOCK` & `SUGGEST` findings each paired with a concrete 4–10 line Before/After fix, plus 2–3 good patterns worth keeping.
