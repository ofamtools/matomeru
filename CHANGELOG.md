# Changelog

## Unreleased

- Give Neon an `architect-reviewer` role and route queue orchestration to the new `opus-orchestrator` profile. The general implementation default stays `opus-implementer`.
- Make pane completion callbacks one-shot by default. `onDone.persistent: true` / `--on-done-persistent` repeats them; needs-input and blocked mailbox notifications remain persistent independently.
- Send a soft architect-reviewer reminder through Antigravity `PreInvocation` at step 50 and every 25 steps afterward. Configure `roleNudges` in `agent_profiles.json` (`enabled`, `start`, `every`, `message`); `enabled: false` opts out. Explicit `MTM_AGENT_PROFILE` selects the profile; otherwise the first enabled profile for the harness in catalog role order is used. Other roles receive no reminder unless configured.
- MCP tool discovery emits an empty `required` array for tools with no required inputs.
- About lists rejected extension catalog rows with their reasons after extension discovery. Set `extensions.showCatalogDiagnostics` to `false` to hide the diagnostics.
- Registered group, word, and line motions reach the existing navigation and text handlers.
- The Markdown web index refreshes registered sources as files change. Set `web.md.autoRefresh` to `false` before starting the server to use manual refresh.
- **Per-model context and prompt budget alerts (D7d).** A pane that crosses its model's budget is flagged in the `1 Panes` rail, the Project Nav and on its border.
  - Telemetry: each hook adapter reads a typed `UsageSnapshot` (`model`, `promptCount`, `turnCount`, `contextTokens`, `contextLimit`, `contextPctUsed`, `contextPctLeft`) from the raw payload before usage blobs are dropped; the daemon keeps it on `PaneTelemetry.usage` and completes it from the pane's session transcript (read-only, incremental, at most every 5 s) when hooks send no tokens. The model falls back to the `--model` of the pane's `harnesses.json` command.
  - Settings: `ui.contextBudgetAlert` (default `true`; `false` keeps the facts and drops the styling), `agent.budgets` (rules matched by exact model, model glob, harness, then `default`, with warn/max thresholds for prompts, turns, context % used, context % left and context tokens), `agent.contextLimits` (context window per model) and `ui.paneStyleRules` (facts to theme tokens).
  - Facts on the pane's container, screen and nav rows: `budgetState`, `overBudget`, `warnBudget`, `budgetReason`, `model`, `promptCount`, `turnCount`, `contextPctUsed`, `contextPctLeft`, `deprecated` (pane field `paneState` is `deprecated`), plus `rowToken` / `borderToken`.
  - Theme tokens (restyle them in `themes.json`): `budget.over.nav`, `budget.over.border`, `budget.warn.nav`, `budget.warn.border`, `pane.deprecated.nav`, `pane.deprecated.border`.
