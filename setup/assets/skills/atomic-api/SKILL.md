---
name: atomic-api
description: Designs a complete, minimal, strictly encapsulated atomic API for one capability or domain concept (single class or multiple isolated classes) following data-first-design. Use when asked for a complete API for something that does X, Y, and Z without missing methods or per-field setters.
---

# atomic-api

Use this skill whenever the user asks for a **complete API** for a specific capability or concept (e.g., pagination, a noun registry, a chord matcher, a filter, a jump history, a selection model) — without waiting for future callers to discover missing methods.

## Core Principles (`data-first-design` + Strict Encapsulation)

1. **Isolate distinct concepts cleanly:** Never pile unrelated concerns onto one god struct. If a request involves two distinct concepts (e.g., *Registry* for discovery/tracking + *PagedSet* for paginated traversal), split them into separate cohesive types that compose cleanly.
2. **Complete atomic operations, zero raw per-field setters:**
   - Expose every meaningful atomic action on the concept — never raw `SetX` / `WithField` setters for every field unless a genuine cross-boundary transition requires it.
   - Internally, methods mutate their own private fields directly (`r.field = newVal`, equivalent to Ruby's `@field = newval`) with zero internal setters.
3. **Read-only from outside (`attr_reader` equivalent):**
   - Keep stateful fields unexported with read-only getters (Go has no `readonly` field modifier).
   - Keep flat input/config DTOs (`Ref`, `Size`, `QuerySpec`) as plain data structs.
4. **ETL Return-Object Closure:**
   - High-level entry points return rich result objects carrying whatever private handle they need (`fetch`, `reader`, `writer`) so callers operate on the returned object directly (`page.NextPage()`, `rec.Related("lane")`, `run.Resume(res)`).

---

## Step 1 — Decompose Into Cohesive Concepts

Given "something that does X, Y, and Z":
- Name the **1 to 3 core concepts** (nouns, never procedural `-Manager`/`-Service`/`-Helper` verbs).
- State in one line what each concept owns and what it explicitly does NOT own.

## Step 2 — Run the Completeness & Symmetry Checklist

For **every** concept, check all 6 atomic method categories before finalizing the API so callers never hit a missing method later:

| Category | What to Check | Concrete Examples |
| --- | --- | --- |
| **1. Construction / Entry** | Clean constructor or `Make(kind, props)` | `PageForKind(kind, pageSize)` |
| **2. Symmetries & Inverses** | Every mutation has its opposite | `NextPage`/`PrevPage`, `FirstPage`/`LastPage`, `Push`/`Pop`, `Star`/`Unstar`, `Track`/`Release` |
| **3. Truthful Predicates** | Callers can ask before acting | `HasNext()`, `HasPrev()`, `Empty()`, `Idle()`, `Contains(ref)`, `AtTop()`, `AtBottom()` |
| **4. Introspection & Counts** | Complete transparency (Law #1) | `PageNumber()`, `PageSize()`, `TotalItems()`, `TotalPages()`, `Kinds()`, `ActiveKinds()`, `Counts()` |
| **5. Composition & Traversal** | Closure returning the same or peer high-level type | `GoToPage(n)`, `Related(hops...)`, `Filter(f)`, `GroupBy(field)`, `Union(other)` |
| **6. Plain Parameter Ergonomics** | Use plain primitives (`int`, `string`) when a wrapper struct adds no value | `PageForKind(kind string, pageSize int)` instead of `PageOpts{Size: 50}` |

## Step 3 — Audit Existing vs Missing (When Extending Existing Code)

When expanding an existing codebase, mark every method explicitly as:
- `[EXISTS]` — already implemented
- `[MISSING]` — atomic gap to add
- `[REMOVE]` — unnecessary raw per-field setter to delete

## Step 4 — Output Format & Enforcement

1. Present the isolated concepts and their complete Go interfaces concisely (`scannable-output`).
2. Show a 3-to-6 line real caller usage example proving composition is crust-free.
3. Add every new stateful type to `TestStatefulAggregatesEncapsulated` (zero exported fields) and write unit tests covering every atomic method, edge case, and inverse pair.
