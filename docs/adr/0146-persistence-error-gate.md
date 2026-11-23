# ADR 0146 — Persistence-error gate, not blanket blank checking

**Status:** Accepted · **Date:** 2026-11-22 · **Refs:** ADR-0027, ADR-0125,
ADR-0145; `internal/gate`, `.golangci.yml`

## Context

`errcheck` catches an ignored non-blank return, but an explicit `_ =` is
treated as a decision. The UI and engine had accumulated blank assignments on
state-changing calls (`AppendEvent`, `ExecContext`, `Put`, `SetRecoveryFlag`),
so a failed write could disappear with no log and no retry.

Enabling `errcheck.check-blank` globally found 50 sites. Most were legitimate
cleanup (`Close`, `Rollback`, `os.Remove`) or response writes whose error cannot
be acted on after the status is sent. A blanket enable would either fail CI on
those or push contributors toward file-wide `nolint` comments, which is the
opposite of the goal.

## Decision

1. **Do not enable `check-blank` globally.** `errcheck` stays at its standard
   setting, so a non-blank ignored error is still a build failure.
2. **Add a focused AST gate.** `internal/gate/gate_persistence_errors_test.go`
   walks production sources and fails when a blank assignment discards a call
   named in `persistenceMethods` (`AppendEvent`, `ExecContext`, `Put`,
   `Transition`, `Commit`, `Save`, budget writes, …). Cleanup and response
   writes are intentionally absent.
3. **Fix the real sites.** Audit-event appends and state writes log the error
   with the relevant job/session/project; transactional updates that can fail
   the operation return it. The config-backup stamp and the migration pragma
   re-enable log rather than discard.
4. **Keep the method list deliberate.** A new persistence method joins the list
   in the commit that introduces it; a method that is genuinely best-effort
   must be named in the gate's comment and handled at the call site.

## Consequences

- Blank `Close`/`Rollback`/cleanup remains allowed and does not require a
  suppression comment.
- A state-changing write cannot be silently discarded; the gate reports
  `file:line: discards <Method> error`.
- The method list is a small maintenance surface. It is explicit and reviewable,
  which is the point.
- This complements, rather than replaces, the UI read-model boundary: after
  ADR-0145 there are fewer UI write sites to audit.

## Evidence

- `TestGatePersistenceErrorsAreChecked` (initially 25 findings; zero after the
  audit), `make lint` green, and the touched package suites green.
- Real fixes include `internal/review` rubric/provenance parse logging,
  `internal/config` backup-stamp logging, `internal/store` foreign-key
  re-enable logging, and logged audit appends in alarms, backup, corrections,
  firstuse, HITL, internalapi, interruptions, MCE, planning, and the UI.
