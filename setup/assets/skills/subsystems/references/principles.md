# Core Architectural Principles (Shared Across All Modes)

Every mode in the `subsystems` skill enforces these non-negotiable engineering rules:

## 1. The Three-Tier Abstraction Ladder (Never Skip Tier 2)
- **Tier 1 — Subsystem Entry (`subsystems/<name>/<name>.go`):**
  - The package IS the namespace (`records`, `catalog`, `actions`, `ui`, `rendering`, `registry`, `config`, `serving`).
  - Export ONE sealed entry struct named after the subsystem (`records.Records`, `ui.UI`, etc.) — **never** include `"Facade"` in any name and **never** double-wrap with an outer `subsystems/<name>.go`.
  - Expose only **1–3 high-level lifecycle verbs** (<=3 lines of delegation each), plus a thread-safe Named Catalog (`Register`/`Get`/`Remove`/`Keys`) and 1-line package shorthand (`records.Query`, `catalog.ForNoun`, `actions.Evaluate`) delegating to `"default"`.
  - Keep internal engines unexported (`type engine struct`).
- **Tier 2 — Intermediate Concepts / Coordinators (Initialized Value Objects + Stateless Facade Mirror):**
  - Cohesive, sealed state-owning concepts initialized ONCE with their domain context (e.g., `caps := capabilities.New(chain)`, `plan := queryplan.New(spec)`, `slot := preview.New(region)`), after which every operation is a 1-line method call (`caps.Mapping()`, `caps.Get(key)`, `caps.Invoke(key, args)`).
  - **Stateless Facade Mirror Rule:** A facade for a pure domain/logic concept holds **zero instance state** — never require callers to initialize a stateful facade when the concept is driven by a domain input like `ContextChain`. Instead, every stateless facade function takes that domain input first and does literally 1 line: construct the initialized Tier 2 object and delegate to the matching method (`capabilities.Mapping(chain) == capabilities.New(chain).Mapping()`, `capabilities.Get(chain, key) == capabilities.New(chain).Get(key)`). Reserve named instance catalogs (`Named[T]`) strictly for I/O-backed subsystems (DB handle, config dir, daemon socket).
  - Rule of thumb: whenever a high-level function exceeds ~10–15 lines of inline cache checks, debounce/token guards, query planning, or assembly over Tier 3 values, extract a Tier 2 concept so the caller reads like 3–5 plain-English method calls.
- **Tier 3 — Atomic Value Objects (`subsystems/values/`, stdlib only):**
  - Pure foundational domain primitives (`Ref`, `Field`, `Size`, `Axis`, `Pagination`, `DataPage`, `Lineage`, `Scope`, `Motion`, `Filter`, `Toast`, `Chord`).

## 2. Strict Encapsulation & Complete Atomic APIs
- **Zero exported fields** on every stateful aggregate, Tier 2 concept, result object, entry point, and engine. (Flat input descriptors like `Ref`, `Size`, `QuerySpec`, `Route` stay plain data.)
- **Zero cross-type field access — even inside the same package.** Every object is the sole manager of its own state; callers always delegate through methods (`sel.Field("count")`, `r.FollowMode()`), never `sel.raw` or `r.followMode`.
- **Complete, human-named, argless-where-possible atomic methods:** cover every transition, inverse (`NextPage`/`PrevPage`, `Open`/`Close`, `Push`/`Pop`), and predicate (`HasNext`, `AtTop`, `AtBottom`, `AtLeft`, `AtRight`, `Empty`, `Idle`). Zero raw `SetX`/`WithField` per-field setters.

## 3. Universal Concept Structs & Concept-First Parameters
- **One universal concept struct across inputs and outputs:** never invent `*Request`/`*Response`/`*Opts`/`*Meta` variants (`Pagination` + `DataPage` — zero `PageRequest`, zero `Unpaged bool`; `nil` means absent).
- **Concept-first facade parameters:** group related sibling fields into cohesive structs (`Sort{Field, Desc}`, `Size{Width, Height}`, `Ref`, `Route`, `Pagination`) instead of parallel primitives. Keep single standalone scalars plain (`set.Page(n, size...)`).
- **Distinct quantity names:** separate bucket cap (`MaxSize`/`Capacity`), actual items in bucket (`ItemCount`), and total sequence items (`TotalItems`).
- **Single backing reference:** cooperating objects (`RecordSet` and `DataPage.Records()`) share one reference with zero slice duplication.

## 4. Law of Demeter & Free Delegation
- Higher-level objects delegate human, logical questions directly (`screen.FocusedRegion()`, `screen.HasOverlay()`, `pagination.PageNumber()`, `region.AtRight()`) so callers never write 3+ hop chains — while staying strictly within each object's logical responsibility boundary.

## 5. Extend by Addition — Rarely Modify Existing Functions (Open-Closed)
- Never hesitate to introduce a new peer subsystem, Tier 2 concept, value object, adapter, or JSON entry when a distinct responsibility emerges.
- Default to **adding** new behavior over bolting `if`/`switch` branches onto existing working functions. Modifying existing functions should be rare and deliberate (bug fix, invariant repair, or debt removal).

## 6. Systemic Data-First & Implicit Graph Rules
- **Instances are data:** schemas, pages (`pages/*.json`), verbs, bindings, routes, themes, and settings belong in JSON config files loaded through ONE universal pipeline, editable live in the app.
- **Zero hidden props, zero color literals, zero per-noun special cases.**
- **Closest-Depth-Wins flat outgoing `Lineage`:** every noun tracks flat outgoing refs + depth (never incoming edges); direct inputs beat inherited refs, closest depth wins, same-depth ties are skipped as singular, and historical children are never rewritten on session/model rotation.

## 7. External Systems & Side-Effect Boundary (`ext/` or `lib/`)
- **Isolate everything we do not completely own:** place all libraries, drivers, and wrappers for external services or side-effecting systems under a dedicated top-level `ext/` (or `external/` / `lib/`) directory — including:
  - Database libraries & drivers (SQLite, Postgres, Redis, etc.)
  - Terminal, PTY, daemon, and TUI transport drivers
  - Third-party background job queues, caches, brokers, and API/HTTP/webhook clients
  - OS process, git, browser/opener, and filesystem side-effect adapters
- **Deep-Subsystem-Only Access:** `ext/` may ONLY be imported deep inside the owning subsystem's private adapter/engine layer (`subsystems/<name>/`). Everyday feature code, host/app orchestration, sibling subsystems, Tier 2 concepts, and Tier 3 `values/` **NEVER** import or talk to `ext/` directly.
- **Enforce Mechanically:** guard `ext/` imports in `deps_test.go` (`TestExtBoundary`) so each `ext/<service>` package has exactly one owning subsystem caller.
