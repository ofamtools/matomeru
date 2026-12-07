# Matomeru

## Constitutional Laws (Read First — Zero Exceptions)

1. **Complete Transparency:** Zero hidden concepts, zero hidden fields, zero hidden behavior. Every concept in the system — including `noun` itself, `page`, `verb`, `binding`, `trait`, `component`, `setting`, `mode`, `route`, and `field` — is a first-class inspectable noun. Never add hiding/omission props (`FormHidden`, `Hidden`, `OmitFrom*`, `HideIn*`, `SkipIn*`, `InternalOnly`).
2. **The Enabling Principle:** *"the goal of these libraries....is to enable and expose possibilities. not impose rules and limtations."* (owner, 2026-11-19). Expose and enable possibilities; never impose restrictions, gate read access, or hide capabilities.
3. **The Only Exception Is No Exceptions (Instances Are Data, Code Is Only the System):** Never write special cases. Go code defines *only* the system (engines, generic renderers, traits, and the atomic action catalog + I/O adapters). Every **instance** — every noun schema, standard page, view layout, binding, theme, setting, and composed verb — belongs in config/data files loaded through one universal schema and pipeline. Any difference in approach between built-in and user/MCP/extension instances is a violation.
4. **Stop Looking for Limitations (Stop-and-Document Protocol):** *"all models need to stop looking for limitations. if any model thinks it found one, it needs to be documented and development needs to stop until i correct the misunderstanding"* (owner, 2026-12-02). Never invent read-only/immutable fields, special-case bridges, hidden/omitted props, parallel renderers, or custom modal subclasses out of standard CRUD priors. Everything on a record is an editable `Property` in one universal pipeline (no "system columns vs user fields", no immutable values omitted from forms, no special-cased settings); a `Modal` is a single reusable `[]ViewNode` container. If any model believes it has hit a limitation, impossibility, or reason for an exception, it MUST **stop development immediately**, document the suspected limitation, and wait for the owner to correct the misunderstanding before writing code. See `~/hub/docs/2026-12-02-zero-limitations-and-single-system-protocol.md`.

## The Single-System Mental Model (Read Before Designing or Coding)

Standard CRUD training priors make models split one system into parallel categories ("system columns vs user fields", "read-only vs editable", "settings vs records", "custom modal subclasses per feature") and then glue them together with bridges that constantly break. **Reject that mental model completely:**

- **One Category — `Property`:** Everything on a record is an ordinary, editable `Property` defined by one universal schema in data. There is no "record column vs field vs system prop vs workspace status" distinction anywhere above `data/`. There are **no immutable/read-only system values** and **no omitted props** — every property (`id`, `kind`, `createdAt`, `updatedAt`, `starStatus`, `pinStatus`, `markStatus`, `archiveStatus`, `snoozedUntil`, declared fields, extra fields, relations) shows on Show, Edit forms, and Index tables and is editable through the exact same pipeline. Whether a property is indexed in a SQLite column, stored in a relation edge, or stored in JSON is purely a private storage detail inside `data/`.
- **Settings Is Not Special:** A Setting is just a record with Properties. Settings, Show, Edit forms, and Noun Index tables all use **one** `(Property, value)` presenter — so every `bool`/two-state badge property is a toggleable badge everywhere, every `enum` property is a picker everywhere, and every `ref` is a link + picker everywhere.
- **One Reusable `Modal` Container (Universal, Reusable, Composable):** Every UI element is **one `ViewNode` primitive** with two orthogonal capability layers: **Layout Traits** (`trait.overlay`, `trait.split`, `trait.region`, `trait.scroll` — owned by `ochazuke`, handling focus movement, focus trapping, `ContextChain`/binding isolation, scroll, resize, and close) and **Domain Scopes** (`Ref`, noun `Kind`, focused `Property`, and immediate relations — owned by data/app). Any page definition can be composed verbatim into a Tab, a Split/Region/Pane, or the single reusable Modal (`[]ui.ViewNode`) with zero `*_modal.go` wrappers. Always look for **Reuse and Config first** before writing any new code.
- **One Renderer Per Surface:** Opt-out settings (such as `show.layout`) change layout geometry or styling inside **one** shared renderer — never by keeping a frozen legacy renderer beside a new one.
- **Enforce With Behavioral + Static Gates:** Regex name-bans alone miss `!facts.column` in JSON bindings or renamed exclusions. Pair static AST/JSON guards (banning `!facts.column`, `!facts.readOnly`, custom `modal.Modal`, `"base": "normal"` on modal modes) with behavioral invariant tests (every property editable on Show + Edit across all layouts; every modal trapping focus and isolating bindings).

This repository holds personal navigation links, selected machine settings, and shared AI instructions. It is also the base for the o-family (ochazuke, oden, matomeru/mtm, nabe, the o-* tools): family work is coordinated from here, and the family rules below apply to it.

- Global Claude/Codex policy lives in `ai/instructions/AGENTS.md`; edit that source, not installed home-directory aliases. Read `ai/instructions/README.md` when changing instruction discovery or checking parity.
- Keep each project's own rules in its own repository's guide; this guide holds hub's rules and the family-wide rules.
- Dotfile settings live in `~/proj/o-dotfiles` (tool and data); see its README. Capture only explicitly managed files; credentials, caches, sessions, and private state stay outside Git.
- **Orchestrators commit in hub (owner, 2026-11-17: "orchestrators can commit for me").** The orchestrating session commits its own hub changes and the lane output it has reviewed, without asking: scoped commits that name their paths (never `git add -A` or `-u` over the whole tree: it holds thousands of untracked files and other sessions' uncommitted edits), through the pre-commit hook. Subagents and lanes do not commit in hub; they report the files they changed. Hub is not pushed.
- Every commit runs `o-dotfiles audit --staged` (`.githooks/pre-commit`). Never bypass it with `--no-verify`; add a reviewed false positive to `.o-dotfiles-allow`.

Matomeru (`mtm`) is a thin terminal app built on ochazuke. These four laws and the single-system mental model come before every other rule here and in the family guide (`~/hub/AGENTS.md`); `setup/assets/ofam-rules.md` carries the same text into every agent's instructions.

## Guards that enforce the laws

The root hygiene tests fail the build when a law is broken. Their ceilings in `hygiene_ceilings_test.go` only shrink: lower one when you remove debt, never raise one.

- `TestNoHidingOrExclusionProps`: no struct field named `FormHidden`, `Hidden`, `OmitFrom*`, `HideIn*`, `SkipIn*` or `InternalOnly` in `data/`, `views/`, `app/`, `internal/` (law 1). Ceiling: zero.
- `TestNoCategoryExclusionGuards`: no binding `when` guard tests a property category (`!facts.column`, `!facts.readOnly`, `!facts.immutable`, `!facts.system`, `!facts.builtin`, `!facts.internal`), and nothing in `views/` or `app/` reads a record's storage (`Facts["column"]`, `row.Column`, `IsUniversalField`, `TwoStateColumns`, `RecordColumns`); where a property is stored is private to `data/` (law 4). Ceiling: zero.
- `TestUniversalPropertyParity`: every property in `data/universal_fields.json` is on the Edit form and takes a real edit through the store, is a focusable row on Show in every `show.layout` (`classic`, `ledger`, `stacked`) that `enter` edits or toggles, and every two-state one is a toggle badge on and off (law 4).
- `TestNoHandRolledListsOrTrees`: no page builds a list or tree out of focusable text rows; use the list, table or tree widget (law 3).
- `TestUniversalTraitCompliance`: every rendered list, tree and table declares the `filter` trait (law 3).
- `TestNoCodeDefinedInstances`: no new noun schema, page, page spec or binding row defined in Go; instances are data (law 3).
- `TestActionCatalogBoundary`: no new bespoke Go command handler; compose existing verbs in data (law 3).
- `TestNoNormalBaseOnModalModes`: no modal mode in `app/modes.json` inherits `"normal"`; a modal's keys are its own binding rows (law 4). Ceiling: zero.
- `TestNoCustomModals`: no new `modal.Modal` implementation in `app/`; a modal is `modal.NewContent` with content (law 4). `customModalCeiling` only shrinks.
- `TestNoColourLiterals` (`theme_colours_test.go`): no colour value (hex, ANSI index, raw SGR escape, Lip Gloss colour) outside the roles table of theme data, and no tone name that ochazuke's token set (`ui/tokens.json`) or `internal/config/theme_tokens.json` does not define; every colour comes from the theme by name. Exceptions go in `theme_colours_allow.json` with a reason (empty today). `TestBuiltinThemesDefineEveryToken` holds every built-in theme to the full set, and `TestThemeChangeRestylesEveryFrame` (`app/theme_restyle_test.go`) renders three frames under two themes and fails on a cell colour outside the theme.
- `TestModalIsolationInvariant` (`app/modal_isolation_test.go`): every modal, opened over an index page, keeps the focus and the context chain inside its overlay and leaves the page behind it alone (law 4).

Run them with `~/bin/heavy env GOWORK=off GOFLAGS=-trimpath go test . -run 'Test(NoHiding|NoCategoryExclusion|UniversalProperty|NoHandRolled|UniversalTrait|NoCodeDefined|ActionCatalog|NoNormalBase|NoCustomModals)'` and `~/bin/heavy env GOWORK=off GOFLAGS=-trimpath go test ./app -run TestModalIsolationInvariant`.

## Feature & Concept Design Docs (`docs/designs/`)

For every new concept, noun, subsystem, or feature set, drop an interactive HTML design doc into `docs/designs/<concept>-design.html` before coding and open it via `mtm web open`:

- **Nested accordions:** `File -> Struct / Class / Stateless Facade -> Fields/Props · Functions/Constructors · Methods -> Outgoing Call Graph`.
- **Call & boundary tracing:** Tag every outgoing call on every method as `INTERNAL` (same struct / private helper), `CROSS-TYPE` (sibling struct via methods only — zero field access), or `CROSS-SUBSYSTEM` (crossing into a peer subsystem or `ext/`).
- **Controls & summary:** Include Expand All / Collapse All, live Search, a Cross-Boundary filter toggle, a Boundary Crossings Matrix, and any JSON noun bundle / page config schema.
- **Reference example:** `docs/designs/checklists-design.html`.
