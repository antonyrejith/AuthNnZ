# ADR-0031: Module map for increments B1 and B2, and contract-first parallel delivery

- Status: proposed (two schema placements marked below need the owner's approval)
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([00 §3](../implementation/00-implementation-plan.md#3-architecture-to-build), [08 §2](../plan/08-engineering-standards.md#2-repository-and-code-structure), ADR-0001, ADR-0014, ADR-0016)

## Context
Increments B1 (identity, authentication, OpenID provider) and B2
(authorization engine) are delivered by many implementation agents working at
the same time on a lower model, following exact briefs
([B1 tasks](../implementation/B1-tasks.md), [B2 tasks](../implementation/B2-tasks.md)).
Parallel work collides on shared files (`ids/kinds.go`, the OpenAPI documents,
`go.mod`, the Management API handler, the matrix fixtures, the application
wiring) and on unclear module boundaries. The plan names the modules only
loosely (`identity`, `authn`, `oauth`, `session`, `keys`, `flow`, `authz`, …)
and says each increment's brief defines its schemas before coding starts
([00 §3.2](../implementation/00-implementation-plan.md#32-data-design)).

## Options considered
1. Let each task create what it needs, including shared files, and resolve
   conflicts at merge time: fast to start, but agents make design decisions
   and merges break each other's work.
2. One task per module, sequentially: no collisions, but the critical path is
   the sum of all modules.
3. Contract-first: a short wave of contract tasks writes every shared artifact
   (identifier kinds, schemas and migrations, audit event types, OpenAPI
   documents and generated servers, handler port fields, fixture files,
   platform packages), then module tasks run in parallel and only fill in files
   they own. Chosen.

## Decision

### Modules (one PostgreSQL schema each, ADR-0014)

| Module (`internal/modules/…`) | Schema | Owns | Increment |
|-------------------------------|--------|------|-----------|
| `identity` | `identity` | users, identifiers and blind indexes, unique attribute values, groups and members, devices, saved segments; config kind `identity.user_schema` | B1 |
| `authn` | `authn` | credentials (password, TOTP, HOTP, recovery codes, WebAuthn), password history, WebAuthn user handles, remembered devices, MDS snapshots; email OTP and magic links (in Valkey); breached-password check | B1 |
| `messaging` | none | template engine (DYN-10), ICU message formatting, email dispatch through the `MESSAGES` stream and SMTP; config kinds `messaging.template`, `messaging.text` | B1 |
| `signing` | `signing` | per-environment token signing keys, rotation, JWKS ([ADR-0006](0006-signing-keys-and-rotation.md)) | B1 |
| `session` | `session` | SSO sessions and their clients; BFF token handler ([ADR-0011](0011-session-model.md)); config kind `session.policy` | B1 |
| `flow` | none | flow engine, node registry, transactions (in Valkey), default flows, MFA policies; config kinds `flow`, `flow.mfa_policy` ([ADR-0004](0004-flow-engine-and-server-driven-ui.md)) | B1 |
| `oauth` | `oauth` | protocol endpoints, client secrets, grants (consents), refresh-token families, authorization codes and opaque tokens (in Valkey); config kinds `oauth.client`, `oauth.api_resource` | B1 |
| `protect` | none | brute-force and stuffing protection, lockout policies, security notifications (counters in Valkey) | B1 |
| `authz` | `authz` | authorization models, relationships, guardrails, decisions, catalog, roles ([ADR-0005](0005-authorization-model-and-engine.md)) | B2 |

New platform packages: `internal/platform/valkey` ([ADR-0026](0026-valkey-client-and-key-layout.md)),
`internal/platform/egress` (SSRF-safe outbound HTTP, plan 08 §3.8),
`internal/platform/ratelimit` (GCRA over Valkey).

**Configuration objects instead of tables.** Applications, API resources,
flows, templates, the user schema, MFA and session policies, authorization
models and policies are configuration objects (plan 04 §2.1): versioned,
validated, published into runtime bundles, read by the data plane from the
bundle. Secrets, credentials, users, sessions, consents and tokens are data
and live in module tables. The config module gains an atomic
create-or-update-and-publish (`config.Module.Apply`, `ApplyTx`), an archive
operation, semantic validators per kind and a bundle-derived cache (task
T1.0a).

**Deviation — owner approval required (D1):** credentials are stored in the
`authn` schema, not in `identity.*` as [00 §3.2](../implementation/00-implementation-plan.md#32-data-design)
lists. Reason: one schema per module (ADR-0014), and credentials are written
by the authentication module, which keeps password hashes, OTP seeds and
WebAuthn keys away from directory code. Fallback if declined: the same tables
in schema `identity`, owned by the identity module, with `authn` calling an
identity facade for every credential write.

**Deviation — owner approval required (D2):** token signing keys are stored in
`signing.keys`, not `keys.signing_keys`. Reason: schema `keys` is owned by the
platform package `keystore` (KEKs and data keys); signing keys have business
rules (rotation, JWKS, Management API) and belong to a module. Fallback: the
table in schema `keys`, with migrations added to `keystore.Migrations()`.

### Contract-first delivery rules

1. **Wave 0 (contracts)** writes every shared file before module work starts:
   identifier kinds, migrations of every B1 schema, audit event type constants
   and registrations (`events.go` in each module facade), OpenAPI documents and
   generated servers, the handler port fields, one fixture file per task with
   pending fixtures, platform packages. Contract tasks touch disjoint files and
   run in parallel.
2. **Module tasks** own the files listed in their brief and nothing else. A
   needed change to a contract file goes back to the Principal Architect as a
   correction to the contract task; the module task does not edit it.
3. **Consumers declare ports.** A module that calls another declares a narrow
   interface in its `internal/app` package whose methods are exactly the
   provider's facade signatures from the brief, so the provider's `*Module`
   satisfies it without adapters. The data types that appear in such
   signatures are written in wave 0 into the provider's facade package
   (`contracts.go`), so consumers compile before the provider exists. Tests
   use fakes until the provider merges; the provider's `<m>test` package
   ships a contract suite the fake must pass.
4. **Migration files** are written by the contract task. A module task that
   needs a schema change asks for a new migration (next number), never edits
   one that has merged.
5. **`go.mod` and `go.sum`** are changed by the task that first imports a
   dependency, with the exact version from the brief. The orchestrator resolves
   merge conflicts in these two files only by running `go mod tidy` on the
   merged tree.
6. **Wiring** (`internal/app/portun`) is written by the integration tasks
   (T1.10a, T2.23), not by module tasks.
7. **Transitional scaffolding** (pending fixtures, generated
   `Unimplemented*Handler` embedding) is allowed only until the increment's
   integration task, whose acceptance criteria require that none remains.

## Consequences
- Module tasks in a wave do not conflict; the critical path is the longest
  chain of real dependencies, not the number of modules.
- Contracts are reviewed once, before code; the cost is a short sequential
  wave at the start of each increment.
- The data plane reads applications, flows and policies from bundles, so it
  keeps serving with the last good bundle when the control plane is down
  (plan 04 §1, static stability).
