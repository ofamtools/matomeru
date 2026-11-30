# Changelog

## Unreleased

- MCP tool discovery emits an empty `required` array for tools with no required inputs.
- About lists rejected extension catalog rows with their reasons after extension discovery. Set `extensions.showCatalogDiagnostics` to `false` to hide the diagnostics.
- Registered group, word, and line motions reach the existing navigation and text handlers.
- The Markdown web index refreshes registered sources as files change. Set `web.md.autoRefresh` to `false` before starting the server to use manual refresh.
- `mtm web open` and `mtm web url` use `web.md.baseURL` for a reachable viewer. `--base-url` overrides it. Supply the absolute file path on the viewer host.
- Set `web.listenAddr` to opt in to a different daemon HTTP listen address for MCP and the Markdown viewer. The default stays on loopback.
