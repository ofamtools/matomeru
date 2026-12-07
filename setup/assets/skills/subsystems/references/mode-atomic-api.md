# Mode: `atomic-api` — Complete Atomic API for One Concept

Use when designing a complete, minimal, strictly encapsulated API for one capability or Tier 2/Tier 3 concept (e.g., pagination, debounce gate, lineage merger, 2D axis, chord matcher, jump history).

## Steps
1. **Decompose into 1–3 cohesive concepts:**
   - Name nouns (never procedural `-Manager`/`-Helper`/`-Service`), tag each as **Tier 2 (Intermediate)** or **Tier 3 (Atomic Value)**, and state what it exclusively owns and what it does NOT own.
2. **Run the 6-Point Completeness & Symmetry Checklist:**
   - **Construction / Entry:** zero-value safe or clean constructor (`&Pagination{}`, `NewPagination(n, max)`).
   - **Symmetries & Inverses:** every transition has its opposite (`NextPage`/`PrevPage`, `FirstPage`/`LastPage`, `Push`/`Pop`, `Open`/`Close`, `Track`/`Release`).
   - **Truthful Predicates:** callers can ask before acting (`HasNext`, `HasPrev`, `AtTop`, `AtBottom`, `AtLeft`, `AtRight`, `Empty`, `Idle`).
   - **Introspection & Distinct Quantities:** unambiguous counts (`MaxSize`/`Capacity` vs `ItemCount` vs `TotalItems`).
   - **Closure & Composition:** methods return the same or peer high-level types (`Page(n, size...)`, `Related(kind)`, `Merge(...)`).
   - **Stateless Facade Mirror:** When a Tier 2 concept is initialized from a domain input (e.g. `caps := capabilities.New(chain)` exposing `Mapping()`, `Get(key)`, `Invoke(key, args)`), mirror the exact same methods as stateless package functions taking that input first and delegating in 1 line (`capabilities.Get(chain, key)` = `capabilities.New(chain).Get(key)`). Never force stateful facade initialization for pure domain concepts.
   - **Concept-First Parameters & Argless Preference:** zero `*Request`/`*Response` variants; argless transitions wherever possible; cohesive structs when 2+ sibling fields belong together.
3. **Audit Existing vs Missing (when extending existing code):**
   - Mark every method `[EXISTS]`, `[MISSING]`, or `[REMOVE]` (raw per-field setters).
4. **Deliverable:**
   - Present the complete Go interface, a 5-line caller example, and the exact unit tests + `TestStatefulAggregatesEncapsulated` entries.
