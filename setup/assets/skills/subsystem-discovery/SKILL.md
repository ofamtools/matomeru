---
name: subsystem-discovery
description: Systematically discovers aggregates, problem-domain subsystems, facade APIs, adapter registries, abstraction levels, and multi-topology Mermaid architectures for a codebase. Use when designing or restructuring a codebase around facades, adapters, and deterministic boundary tests.
---

# subsystem-discovery

Use this skill to discover a codebase's subsystems from real evidence rather than guessing.
Always deliver the full report as a linked Markdown artifact (`report-and-guide`) and summarize vertically (`scannable-output`).

## 1. Inventory the real surface first

Before naming any subsystem, gather actual counts from the repo:

- **Actions / verbs:** Every CLI command, MCP tool, key binding, HTTP route, and hook event.
- **Nouns / data shapes:** Every schema, table, config file, and core aggregate.
- **Side effects:** Every write to disk, SQLite, network, PTY, git, or external process.
- **Packages:** Current directory tree and dependency graph.

Never invent capabilities the repo does not have, and never hide existing ones.

## 2. Start with high-level facades first

Defer low-level plumbing (SQLite, disk, files, process details) until the top-level concerns are locked in.
Start from the **flat, high-level facades** that actually drive the app:

1. **Action Handling (`action_handling/`):**
   Takes raw input (keys, CLI args, MCP JSON-RPC, hooks).
   Resolves it into an atomic action and invokes a peer facade.
2. **Records (`records/`):**
   The universal noun/graph surface: CRUD, props, refs, relations, queries, maps, and history.
   Every noun passes through this flat peer facade so special cases cannot creep in.
3. **UI (`ui/`):**
   Takes declarative data (JSON / specs) and builds a composable `ViewNode` tree.
   Zero store access, zero mutation.
4. **Serving (`serving/`):**
   Live services and sessions: daemon, panes, harnesses, probes, turns, web/MCP servers, schedules.
5. **Messaging (`messaging/`):**
   Scoped strictly to `Receiver` and `Inbox` (queues/stacks of messages per receiver: mail, questions, Q&As).
   Alerts/toasts belong in `notifications/`, not `messaging/`.
6. **Filesystem (`filesystem/`):**
   Whole filesystem operations (`list`, `read`, `write`, `stat`, `diff`, `search`, `watch`).
   Higher-level repo/code/git subsystems build on top of `filesystem/`.

Keep subsystems **flat** inside one `subsystems/` folder by default.
One subsystem calls another through its facade at runtime; it never nests or owns it.

## 2b. Design both the Aggregate and the polymorphic Result

Never model only inputs. For every high-level facade, apply the **ETL Aggregate-Centered Principle**:
- **DB-Configured Aggregate (holds FKs):** One central aggregate configured in data/DB whose foreign keys point to the schemas, bindings, routes, settings, and adapters it needs (just as an ETL `Job` points to `Server`, `Credentials`, `FileFormat`, and `Compression`).
- **Tiny High-Level Facade (1–3 lifecycle methods only):** Facades expose ONLY high-level entry verbs (e.g., `Load`/`Query`/`Create`, `Evaluate`/`Execute`/`Cancel`, `Open`/`Mount`/`Project`, `Paint`). All mid-to-low-level operations live on the **returned Aggregate or Result Object**.
- **Strict Encapsulation:** Stateful aggregates and result objects have **zero exported fields**, interact only through methods, manage only their own internal data, and are the sole owner of their internal data.
- **Polymorphic Result interfaces:** Value objects implement overlapping interfaces (`Capable`, `Viewable`, `Result`, `Iterable`, `Navigable`) so callers traverse, resolve, and render uniformly without type switches.

## 3. Separate levels of abstraction strictly

Every subsystem follows one 4-layer call chain:

```mermaid
flowchart TD
  subgraph Entry["Action Handling (subsystems/action_handling/)"]
    IN["CLI / MCP / Keys / Hooks"] --> ACT["Resolved Action"]
  end
  subgraph Sub["Subsystem (subsystems/name.go + subsystems/name/)"]
    F["Facade (1-line delegation only)"]
    A["Adapter (high-level orchestration)"]
    M["Mid-level Value Objects & Aggregate"]
    L["Low-level Leaf Ops (ONLY mutations & I/O)"]
    R["Result Value Object"]
    F -->|Adapters.ByKey| A
    A --> M
    M --> L
    L --> R
  end
  ACT --> F
```

Rules for every layer:
- **Facade:** 1-line adapter lookup and same-method delegation. Zero logic, zero I/O.
- **Adapter:** High-level workflow orchestration. Delegates downward or calls sibling facades.
- **Mid-level:** Pure value objects, queries, and one Aggregate holding fast-changing config/data.
- **Low-level (`ops/`):** The ONLY layer allowed to mutate data or execute I/O.
- **Result:** Encapsulated value object preserving data and operation context (`data-first-design`).

## 4. Explore multiple topologies before locking in

Never present only one folder layout.
Generate at least **3 to 10 distinct topologies** using Mermaid `subgraph` diagrams, such as:

- Universal aggregates (flat core)
- Universal aggregates with nested sub-facades
- Strict problem-domain flat list
- Concentric rings (kernel, domain, entry)
- Unidirectional dataflow pipeline
- Project-anchored hierarchy (project + subsets)
- Pure data world vs effectful runtime world
- Turn / provenance-centric flow
- Cross-cutting mechanics x JSON domain packs
- Multi-repo boundary split

When naming a foundational aggregate, offer **8 to 12 candidate names** (verbs, `-ing`, nouns, structural metaphors) so the owner can pick the exact vocabulary.

## 5. Specify deterministic enforcement tests

Every structural rule must pair with a deterministic test:

- **Anatomy test:** Every subsystem has `subsystems/<name>.go` (the facade, never `facade.go`) alongside `subsystems/<name>/` (`adapters`, `result`, `ops/`).
- **Facade purity AST test:** Exported facade methods only delegate in 1 to 2 statements.
- **Leaf side-effect AST test:** Store writes and OS/network/exec imports allowed only in `ops/`.
- **Action dispatch test:** Action catalog handlers route only through facades (ratcheted to zero legacy).
- **Boundary import test:** Subsystems never import another subsystem's internals; cross-calls use facades.

## 6. Deliver

1. Save the full Markdown report to a durable path (e.g. `~/hub/o-plans/docs/`).
2. Register as a linked `document` and `ui.page` (`report-and-guide`).
3. Open it in the browser with `mtm web open <file>`.
4. Reply in chat with a vertically scannable summary (`scannable-output`, <=10 lines, short lines).
