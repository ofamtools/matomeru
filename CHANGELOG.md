# Changelog

## Unreleased

- The built-in harnesses are data: `harness/defaults.json` (the shape of `harnesses.json`, read by the same parser) replaces the Go literal. `aliasOf` names a second name of another harness (`antigravity` is `aliasOf: "agy"`) in place of the name check.

## v1.62.0

- `mtm setup` writes the HTTP MCP entry of each harness with the caller's pane: Claude Code `headers` `X-MTM-Pane-ID: ${MTM_PANE_ID:-}` (empty outside a pane), Gemini CLI `headers` `${MTM_PANE_ID}`, Codex `env_http_headers`. Antigravity's `mcp_config.json` has no documented expansion and is unchanged. The daemon reads an empty or unexpanded `X-MTM-Pane-ID` as no pane. Sync adds the header to an existing entry of the shape setup wrote (HTTP, a local daemon `/mcp` URL, nothing else); any other existing entry is replaced only with `--force`.

- Work an agent starts from a pane is claimed by the pane. Over the daemon HTTP MCP the pane in the `/mcp/<pane>` path (or `X-MTM-Pane-ID`) is the default pane, and the pane's own task the default task, for every tool documenting `$MTM_PANE_ID`/`$MTM_TASK_ID`. `lane.start` also makes the task claimed by the pane; `data.create` of a kind whose schema declares an outgoing `claim` of panes (lane, queue, task) claims the creating pane. Pane show lists "Claimed by" (lanes, tasks, queues); task show lists "Worked by" panes.

## v1.61.0

- The record actions picker (`;`) has two levels. Level 1 lists the context chain of the focus, innermost first, and under each item its direct relations (ref fields, then relation edges in both directions). `l`, `right` or `enter` lists the actions of the highlighted record; `h`, `left` or `esc` steps back to the same row. Running an action closes both levels and targets the highlighted record. Settings: `actions.contextChainPicker` (default `true`; `false` opens the actions of the focused record directly) and `actions.contextRelationsLimit` (default `8`, 1 to 50; relations listed under each chain item).

## v1.60.0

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
- Panes gain a `deprecated` state (`paneState`), apart from archived: a deprecated pane stays listed and readable and carries a `DEPRECATED` badge. `pane.deprecate` / `pane.undeprecate` set and clear it from the palette, `mtm pane deprecate|undeprecate <pane-id>` and MCP. Sending to a deprecated pane is never refused; `pane.send` only adds a notice naming the pane that continues it.
- Each agent pane can carry one rolling handoff document (`pane --handoff--> document`, stored under `handoffs/` in the managed files directory). A cheap headless model rewrites it in the background from the previous handoff and the transcript added since, so the pane's own model spends nothing on it. `pane.handoff.refresh` (`mtm pane handoff refresh <pane-id>`) rewrites it on demand.
- Settings: `agent.autoHandoff` (default `true`; `false` turns the background summarizer off), `agent.handoffHarness` (default `claude-fable`; any harness id), `agent.handoffEveryTurns` (default `10`; `0` turns the turn cadence off) and `agent.handoffOnBudgetWarn` (default `true`).
- `harnesses.json` entries accept `headless` (arguments appended to `command` to run the harness once with the prompt on stdin) and `headlessStrip` (arguments of `command` dropped for that run). `claude` and `codex` have both built in, and a custom harness running the same program inherits them. The handoff summarizer reads a transcript it did not write, so it runs without tools: `claude -p --tools "" --strict-mcp-config`, `codex exec --sandbox read-only`, and every `--dangerously-*` flag of the interactive command is always dropped. `MTM_HANDOFF_SUMMARIZER_CMD` replaces the command with a shell command.
- `pane.rotate` (`mtm pane rotate <pane-id> [--harness H]`, palette, MCP) replaces a long-running pane in one step: it refreshes the handoff document if stale, marks the pane deprecated, spawns a fresh pane that inherits its task, open lanes (not done, merged or cancelled) and working directory, relates `newPane --continues--> oldPane` and `newPane --handoff--> document`, and starts the new session with a prompt naming the handoff document path.
- The daemon evaluates each pane's budget (the same `agent.budgets` / `agent.contextLimits` rules the app styles panes with) as hook usage arrives, and refreshes the pane's handoff document once each time the pane crosses from ok into warn or over (`agent.handoffOnBudgetWarn`).
