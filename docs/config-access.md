# Access to configuration data

`mtm config defaults` prints pretty JSON keyed by domain. Select one domain with
`--kind bindings`, `--kind settings`, or another kind listed by `config sources`.
Bindings are the complete default array, including defaults still defined in Go.
A domain with multiple source files returns an object keyed by source filename.

`mtm config defaults --dir DIR` writes the complete defaults inventory beneath
DIR and prints a JSON manifest. `--kind KIND` limits this to one domain. Files
are pretty-printed JSON; every field in the packaged source files is preserved.
Bindings are exported both as a complete `bindings.json` aggregate and as their
original `bindings/*.json` source files. Counts use the aggregate only.

Each file is staged beside its target and renamed atomically. Existing files at
those exact names are replaced; unrelated files remain. The directory as a whole
is not a transaction: an I/O failure can leave earlier files published. Use a
separate export directory when keeping an edited copy. The manifest lists every
successfully written file on success.

`mtm config sources --json` reports each domain's default count, exact override
path, drop-in directory, existence and override count. Without `--json` it prints
a table. The config root is `$MTM_CONFIG_DIR`, then `$XDG_CONFIG_HOME/matomeru`,
then `~/.config/matomeru`. Counts describe source definitions: array rows, wrapped
collection entries, object keys, or one noun/page per file. Override counts are
raw declarations, not the number of effective changes; shadowed declarations
still count. Parse/read failures appear in the source's `error` field. A blank
user path means there is no single-file loader for that domain. `pages` uses
`pages/*.json`. Modes and composed verbs are currently packaged-only.

`mtm config edit KIND --path` prints the exact override filename without touching
the filesystem. Without `--path`, it exclusively creates a minimal valid JSON
file if missing, then opens `$EDITOR` (or `vi`). Existing bytes are never replaced.
Editor options such as `code --wait` work; the filename is passed separately and
is safe even with spaces. `schemas` is an alias for `nouns`, whose override is
`schemas.json`. Directory-only domains are edited as individual files using the
path reported by `sources`.

The MCP gateway exposes read-only `config.defaults` (`kind`, default `all`) and
`config.sources` with the same payloads as the CLI. Neither has a materialization
or editor operation. These reads do not require an actor permission, a store
lookup, or schema refresh. The binary supplies its defaults provider explicitly
to both stdio/CLI MCP and the daemon's HTTP MCP gateway.

## Binding drop-ins

Load precedence, from lowest to highest:

1. Packaged defaults and mounted extension defaults.
2. Files directly in `<configDir>/bindings/` ending in `.json` or `.jsonc`, in
   sorted filename order. Later files override earlier ones.
3. `<configDir>/bindings.json`, the binding editor's own file.

Files use the existing binding JSON/JSONC format. Unrecognized extensions and
subdirectories are ignored. Invalid files produce warnings and do not prevent
valid files loading. `mtm binding check` validates the same drop-in layer. The
binding editor continues to save only its own `bindings.json` layer; it does not
flatten drop-ins into that file. Reload/restart the app after changing drop-ins.

## Inventory provenance

Nouns, presentations, pages, routes, composed verbs, binding source files,
harnesses, semantic theme tokens, pane style rules, budgets, shared status
columns and extension catalogs are exported from their original embedded files.
The configuration-access catalog itself is available as `config_domains`.

Some defaults still live in Go in this build. The exporter serializes the actual
runtime providers for settings, modes, complete bindings, effective default
theme, handler rules, agent profiles and prompt segments; it does not maintain
separate copies of their values. `actions.json` starts as an empty array because
user-defined actions have no packaged instances. `drafts`, `focus`, and `hooks`
report their existing user files but have no packaged default file to export.
