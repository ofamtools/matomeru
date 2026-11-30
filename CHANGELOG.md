# Changelog

## Unreleased

- Give Neon an `architect-reviewer` role and route queue orchestration to the new `opus-orchestrator` profile. The general implementation default stays `opus-implementer`.
- Make pane completion callbacks one-shot by default. `onDone.persistent: true` / `--on-done-persistent` repeats them; needs-input and blocked mailbox notifications remain persistent independently.
- Send a soft architect-reviewer reminder through Antigravity `PreInvocation` at step 50 and every 25 steps afterward. Configure `roleNudges` in `agent_profiles.json` (`enabled`, `start`, `every`, `message`); `enabled: false` opts out. Explicit `MTM_AGENT_PROFILE` selects the profile; otherwise the first enabled profile for the harness in catalog role order is used. Other roles receive no reminder unless configured.
- MCP tool discovery emits an empty `required` array for tools with no required inputs.
- About lists rejected extension catalog rows with their reasons after extension discovery. Set `extensions.showCatalogDiagnostics` to `false` to hide the diagnostics.
- Registered group, word, and line motions reach the existing navigation and text handlers.
- The Markdown web index refreshes registered sources as files change. Set `web.md.autoRefresh` to `false` before starting the server to use manual refresh.
