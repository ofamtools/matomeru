---
name: subsystems
description: Self-contained, portable skill for designing, building, auditing, and reviewing clean-room encapsulated Go/domain subsystems across 3 abstraction tiers (Tier 1 Subsystem Entries, Tier 2 Intermediate Concepts, Tier 3 Atomic Value Objects). Supports 6 targeted modes — discover, spec, atomic-api, build, review (dirty/commit/branch/PR), and refactor-plan — running ONLY the requested step, or presenting a full menu and asking what to run when invoked with no context.
---

# subsystems

One portable, self-contained toolkit for clean-room encapsulated subsystem engineering. Copy or share this entire `subsystems/` skill folder as-is — all references live in `references/` and portable subagent definitions live in `agents/`.

## Bundled Agent Definitions (`agents/`)

Install these alongside the skill (e.g. symlink `agents/*.md` into `~/.claude/agents/` or your CLI's agents directory):

- **`agents/subsystem-researcher.md`** — read-only discovery, AST/file inventory, call-chain & Tier-2 gap scanner (recommended: cheap/fast model).
- **`agents/subsystem-builder.md`** — clean-room Tier 1/2/3 implementation & test worker (recommended: mid/strong coding model).
- **`agents/architecture-reviewer.md`** — read-only 8-point strict diff/PR reviewer with Before/After fixes (recommended: top reasoning model).

---

## Rule 0 — No-Context Invocation (Always Show Menu & Ask First!)

If the user invokes this skill directly with **no specific task, mode, or target** (e.g. `/subsystems`, `"run subsystems"`):

1. **DO NOT start editing files or running stages automatically.**
2. Print the compact **What This Skill Can Do** table below with copy-pasteable examples.
3. Ask the user **three short questions** (or use `ask_question` if available):
   - **Which single step/mode** do you want to run?
   - **What target** should it run on? (whole repo, specific subsystem/path, uncommitted dirty diff, specific commit, branch, or PR)
   - **Subagent models & invocation method** (showing our recommended defaults below — ALWAYS ask so the user chooses which model to use and how to invoke it!).
4. **Never run all stages in one shot.** Execute ONLY the requested stage, report its concrete output/artifact, and wait for the user to choose the next step.

---

## Subagent Strategy — Always Delegate & Ask for Models + Invocation

Always use **subagents** for codebase research, AST/file inventories, parallel disjoint builds, and independent `review` passes so the lead session stays fast and focused on judgment. **Before spawning subagents for the first time in a session, recommend models by tier AND ask the user to confirm:**

| Role | Recommended Model Tier (Default Suggestion) | Why |
|---|---|---|
| **Research / Investigation / Scans** | Cheap & fast (e.g. `flash` / `haiku` / `codex-astra` / `mini`) | High-volume file reads, AST counts, call-chain gathering |
| **Implementation / Parallel Builds** | Mid-to-strong coding (e.g. `claude-fable` / `sonnet` / `codex-sol`) | Clean-room subsystem packages, unit tests, refactors |
| **Architecture / Spec Synthesis / Strict Review** | Top reasoning (e.g. `opus` / `pro` / `neon` / `inherit`) | Interface design, Tier 2 decomposition, strict pre-PR review |

**Always ask how the user wants subagents invoked** (present options that exist in the user's environment):
1. **Native subagents** (built-in `Agent` / `invoke_subagent` tool with chosen model)
2. **Matomeru panes** (`mtm pane spawn --harness <claude-fable|claude-opus|codex-sol|codex-astra>`)
3. **Local CLI background jobs** (`claude`, `codex`, `omp`, etc.)

Never silently hardcode an expensive model for bulk research or silently pick an invocation harness without asking first.

---

## What This Skill Can Do (6 Targeted Modes)

| Mode | Purpose | Example Invocations | Reference File |
|---|---|---|---|
| **`discover`** | Map an existing codebase into clean peer subsystems, line-cited call chains, and pain points (read-only research) | `subsystems discover` · `subsystems discover ./app` | `references/mode-discover.md` |
| **`spec`** | Design ONE canonical subsystem Master Spec (package-as-namespace entry, Tier 2 intermediates, Tier 3 values, AST gates) | `subsystems spec ui` · `subsystems spec records` | `references/mode-spec.md` |
| **`atomic-api`** | Design a complete, minimal, strictly encapsulated atomic API for one capability or Tier 2/Tier 3 concept (zero missing inverses/predicates) | `subsystems atomic-api pagination` · `subsystems atomic-api debounce-gate` | `references/mode-atomic-api.md` |
| **`build`** | Execute a clean-room build with `deps_test.go` firewall, parallel workers, deterministic AST guards, and live verification | `subsystems build records` · `subsystems build ./subsystems/serving` | `references/mode-build.md` |
| **`review`** | Run the strict, constructive read-only **`architecture-reviewer`** agent on a diff — every finding paired with a realistic Before/After fix | `subsystems review dirty` · `subsystems review commit <sha>` · `subsystems review branch main` · `subsystems review pr 172` | `references/mode-review.md` |
| **`refactor-plan`** | Audit existing code to extract missing **Tier 2 intermediate concepts**, emit atomic `[NEW]`/`[ADD]`/`[DELEGATE]` steps grouped by function + full concept API catalog (read-only) | `subsystems refactor-plan ./subsystems` | `references/mode-refactor-plan.md` |

---

## Execution Protocol (When a Mode IS Specified)

1. Always read **`references/principles.md`** first (the shared architectural laws across all 6 modes).
2. Read **only** the matching **`references/mode-<mode>.md`** file for the requested stage.
3. If the target (subsystem name, directory, or diff scope) is missing or ambiguous, ask ONE concise clarifying question before acting.
4. **Delegate cleanly:**
   - Use read-only subagents (or external workers via `mtm pane spawn` when Matomeru is active) for bulk codebase exploration, parallel disjoint subsystem builds, and independent `review` passes.
   - Reserve the lead session for architectural judgment, diff review, synthesis, and landing.
5. Finish with a concise, vertically scannable summary of what this single stage produced, and ask which next stage (if any) the user wants to run.
