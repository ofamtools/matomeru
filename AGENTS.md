# Matomeru

## Constitutional Laws (Read First — Zero Exceptions)

1. **Complete Transparency:** Zero hidden concepts, zero hidden fields, zero hidden behavior. Every concept in the system — including `noun` itself, `page`, `verb`, `binding`, `trait`, `component`, `setting`, `mode`, `route`, and `field` — is a first-class inspectable noun. Never add hiding/omission props (`FormHidden`, `Hidden`, `OmitFrom*`, `HideIn*`, `SkipIn*`, `InternalOnly`).
2. **The Enabling Principle:** *"the goal of these libraries....is to enable and expose possibilities. not impose rules and limtations."* (owner, 2026-11-19). Expose and enable possibilities; never impose restrictions, gate read access, or hide capabilities.
3. **The Only Exception Is No Exceptions (Instances Are Data, Code Is Only the System):** Never write special cases. Go code defines *only* the system (engines, generic renderers, traits, and the atomic action catalog + I/O adapters). Every **instance** — every noun schema, standard page, view layout, binding, theme, setting, and composed verb — belongs in config/data files loaded through one universal schema and pipeline. Any difference in approach between built-in and user/MCP/extension instances is a violation.

Matomeru (`mtm`) is a thin terminal app built on ochazuke. These three laws come before every other rule here and in the family guide (`~/hub/AGENTS.md`); `setup/assets/ofam-rules.md` carries the same text into every agent's instructions.

## Guards that enforce the laws

The root hygiene tests fail the build when a law is broken. Their ceilings in `hygiene_ceilings_test.go` only shrink: lower one when you remove debt, never raise one.

- `TestNoHidingOrExclusionProps`: no struct field named `FormHidden`, `Hidden`, `OmitFrom*`, `HideIn*`, `SkipIn*` or `InternalOnly` in `data/`, `views/`, `app/`, `internal/` (law 1). Ceiling: zero.
- `TestNoHandRolledListsOrTrees`: no page builds a list or tree out of focusable text rows; use the list, table or tree widget (law 3).
- `TestUniversalTraitCompliance`: every rendered list, tree and table declares the `filter` trait (law 3).
- `TestNoCodeDefinedInstances`: no new noun schema, page, page spec or binding row defined in Go; instances are data (law 3).
- `TestActionCatalogBoundary`: no new bespoke Go command handler; compose existing verbs in data (law 3).

Run them with `~/bin/heavy env GOWORK=off GOFLAGS=-trimpath go test . -run 'Test(NoHiding|NoHandRolled|UniversalTrait|NoCodeDefined|ActionCatalog)'`.
