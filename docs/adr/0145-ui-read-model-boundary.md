# ADR 0145 — UI read-model boundary

**Status:** Accepted · **Date:** 2026-11-22 · **Refs:** ADR-0027, ADR-0125;
`internal/ui`, `internal/readmodel`, `internal/store`, `internal/project`

## Context

The local UI grew a second persistence path: handlers under `internal/ui`
queried SQLite directly for dashboard counts, run history, search, the memory
inspector, and the runtime inspector. That had three costs:

- the UI held the single writer connection while rendering, which the
  single-connection discipline (ADR-0027) and the writer/read split (ADR-0125)
  exist to avoid;
- queries duplicated repository invariants and drifted from the domain packages
  that own the tables;
- UI code wrote `system_state` directly, so "the UI renders state" was a
  convention rather than a structural rule.

## Decision

1. **Domain-owned reads stay in the domain.** `project.Repo` gains `List` and
   `Count`; `store` gains typed `system_state` get/put/delete and `Ping`.
2. **Composite views live in `internal/readmodel`.** It owns the joins the UI
   needs (dashboard counts, run history, search, memory and runtime inspectors)
   and returns typed structs. It reads through the store's read pool and drains
   every row set before returning.
3. **The UI writes nothing to the database.** A UI setting or progress marker
   goes through a store method; a background run writes through the service that
   owns it.
4. **The boundary is executable.** `internal/gate/gate_ui_data_test.go` fails
   the build if a production file under `internal/ui` imports `database/sql` or
   calls `.DB()`. A new view adds a read-model or repository method instead.

## Consequences

- The UI has one data path; handler tests can use a real store without giving
  the UI SQL.
- Read-model methods return errors instead of silently rendering zeros; the
  handlers surface them through the existing `fail` path.
- The read model is a new package to cover and keep thin. It must not become a
  god package: joins stay near the view that needs them, and domain-owned data
  stays in its repository.
- No schema change and no write move beyond `system_state`.

## Evidence

- `TestGateUINoDirectDatabaseAccess`, `TestListOrdersByPriorityAndReturnsFullRows`,
  `TestSystemStateRoundTrip`, `TestProjectCountAndSearch`.
- `make check` green; the UI suite passes with the read model.
