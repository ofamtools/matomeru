# Changelog

## Unreleased

### Added

- **Per-model context and prompt budget alerts (D7d).** A pane that crosses its model's budget is flagged in the `1 Panes` rail, the Project Nav and on its border.
  - Telemetry: each hook adapter reads a typed `UsageSnapshot` (`model`, `promptCount`, `turnCount`, `contextTokens`, `contextLimit`, `contextPctUsed`, `contextPctLeft`) from the raw payload before usage blobs are dropped; the daemon keeps it on `PaneTelemetry.usage` and completes it from the pane's session transcript (read-only, incremental, at most every 5 s) when hooks send no tokens. The model falls back to the `--model` of the pane's `harnesses.json` command.
  - Settings: `ui.contextBudgetAlert` (default `true`; `false` keeps the facts and drops the styling), `agent.budgets` (rules matched by exact model, model glob, harness, then `default`, with warn/max thresholds for prompts, turns, context % used, context % left and context tokens), `agent.contextLimits` (context window per model) and `ui.paneStyleRules` (facts to theme tokens).
  - Facts on the pane's container, screen and nav rows: `budgetState`, `overBudget`, `warnBudget`, `budgetReason`, `model`, `promptCount`, `turnCount`, `contextPctUsed`, `contextPctLeft`, `deprecated` (pane field `paneState` is `deprecated`), plus `rowToken` / `borderToken`.
  - Theme tokens (restyle them in `themes.json`): `budget.over.nav`, `budget.over.border`, `budget.warn.nav`, `budget.warn.border`, `pane.deprecated.nav`, `pane.deprecated.border`.
