# ADR-0029: Cedar guardrail policies with cedar-go

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (D-05, AUTHZ-05, AUTHZ-21, [04 §5.1–5.3](../plan/04-architecture.md#51-one-model-three-layers))

## Context
Guardrails (separation of duties, time, IP, assurance level, risk, explicit
per-user deny) are Cedar `permit`/`forbid` policies with deny-overrides
(plan 04 §5.1). The plan names `cedar-go`. The engine is Go; Cedar's reference
implementation is Rust.

## Options considered
1. Cedar's Rust implementation through WebAssembly (wazero): reference
   semantics, but a WASM call per decision and a second runtime in the PDP.
2. **`github.com/cedar-policy/cedar-go` v1.9.4** (Apache-2.0, released
   2026-11-23; the baseline lists v1.9.3, v1.9.4 is a later patch of the same
   minor): native Go, maintained by the Cedar project, passes the Cedar
   corpus tests shipped in its repository; schema validation and batch
   (partial) evaluation are in `x/exp` packages. Chosen.

## Decision
- **Library:** cedar-go v1.9.4, imported only by
  `internal/modules/authz/internal/guardrail` (depguard). Packages used:
  `cedar` (policies, `Authorize`), `types`, and `x/exp/schema` (validation at
  publish) and `x/exp/batch` (data filtering, AUTHZ-11). The `x/exp` APIs may
  change between versions; they sit behind our wrapper and every upgrade runs
  the wrapper's tests.
- **Storage:** configuration kind `authz.policy_set` (spec: Cedar text,
  optional annotations `@id`, `@description`, `@severity`), published in
  bundles and compiled once per bundle into a `cedar.PolicySet`.
- **Schema:** generated from the published authorization model: each model
  type becomes an entity type (`User`, `Group`, `Document`, …), actions are
  the model's permissions (`Action::"document:can_view"`) and catalog keys
  (`Action::"api:invoices:approve"`), context has `authn` (`acr`, `aal`, `amr`),
  `request` (`ip`, `time`, `country`), `risk` (`score`), `device`
  (`managed`, `posture`) and caller-supplied attributes. Policies that do not
  validate against the schema are rejected at publish.
- **Entities:** built per request from the AuthZEN subject, resource and
  action plus attributes from the PIP (AUTHZ-19); parents are not expanded
  through the relationship graph (relationships are the engine's job), so
  policies reason on attributes and context, not on graph traversal.
- **Combination (deny overrides):** decision = (relationship permit OR any
  Cedar `permit`) AND no Cedar `forbid`. Policies annotated
  `@mode("shadow")` are evaluated and logged but never change the decision
  (AUTHZ-09 shadow mode).
- **Explicit per-user deny (AUTHZ-21):** written as generated `forbid`
  policies in a system policy set `system/direct-deny`, maintained by the
  direct-permissions API, so they win over every grant.
- **Limits:** 10,000 policies per environment, 64 KiB per policy, evaluation
  timeout 20 ms per request (exceeding it denies, fail closed, and logs
  `guardrail_timeout`).
- **Analysis:** "this change only narrows access" (plan 04 §5.3) is answered
  in B2 by the what-if simulation over recorded decisions (AUTHZ-09); formal
  SMT-based analysis (Cedar's symbolic compiler) is not available in Go and
  is not part of B2.

## Consequences
- Guardrails run in-process at native speed in the PDP and in the edge PDP.
- Formal policy analysis waits for a Go implementation or a later WASM
  integration; simulation covers the B2 need.
