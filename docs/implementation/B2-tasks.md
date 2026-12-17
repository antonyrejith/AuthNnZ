# B2 — Detailed Task Briefs: Authorization Engine

**Status: proposed by the Principal Architect, 17 December 2026.** Written at
the start of B2 as [00 §4.3](00-implementation-plan.md#43-later-increments)
requires. Every one of the 29 B2 features of the
[requirement map](01-requirement-map.md#b2--authorization-engine) is owned by
exactly one task ([coverage table](#coverage-table)). The rules of
[B1 §1](B1-tasks.md#1-rules-for-every-b1-task) apply unchanged to every B2
task (files owned, layers, audited writes, errors, logs, clock, tests with
`// Covers:`, matrices, coverage, dependencies, gates, hand-back report).

| ADR | Decision used by B2 |
|-----|---------------------|
| [0005](../adr/0005-authorization-model-and-engine.md) | Model language, own engine (D-05), relationship storage, evaluation |
| [0028](../adr/0028-consistency-tokens.md) | Consistency tokens, watch, cache invalidation |
| [0029](../adr/0029-cedar-guardrails.md) | Cedar guardrails with cedar-go, deny overrides, explicit deny |
| [0026](../adr/0026-valkey-client-and-key-layout.md) | Valkey keys for check caches and PIP caches |
| [0030](../adr/0030-administrator-identities.md) | Administrator realm; scope-based admin authorization replaced in T2.21 |
| [0031](../adr/0031-module-map-b1-b2-and-contract-first-delivery.md) | Module `authz`, contract-first rules |

## 1. What can start now and what needs B1

B2's engine depends only on B0 (database, audit, config bundles, CEL, bus)
plus two B1 wave-0 contract tasks that are being written now (T1.0a
identifier kinds and config extensions, T1.0d Valkey). Its HTTP surfaces and
the features that are about users, groups, tokens and administrators need B1.

| Starts now (B0 + B1 wave 0) | Needs B1 modules |
|-----------------------------|------------------|
| T2.0a, T2.0b, T2.1, T2.2, T2.3, T2.4, T2.6 (engine), T2.7, T2.8, T2.12 (engine), T2.16, T2.17, T2.18, T2.22 | T2.0c (after T1.0c: same Management document), T2.5 HTTP layer (token authentication, T1.8a), T2.9 (identity groups, T1.1b), T2.10 (after T2.9), T2.11 (after T2.5 and T2.14), T2.13 (after T2.5), T2.14 (reporting needs client credentials, T1.6b), T2.15 (token minting, T1.6a and T1.6d), T2.19 (user tokens, T1.6a), T2.20 (JWT verification, T1.6d), T2.21 (replaces B1's scope authorizer, T1.8a) |

## 2. Task index

| Task | Title | Features | Owner role | Depends on | Group | Class |
|------|-------|----------|-----------|-----------|-------|-------|
| T2.0a | Contracts: `authz` facade skeleton, events, shared internal types, config kinds, depguard | — | Principal Architect + Backend | T1.0a | A0 | L |
| T2.0b | Schema `authz` and migrations | — | Database | B0 | A0 | L |
| T2.0c | API contracts: Authorization API document, Management additions, generated servers | — | Backend | T1.0c | A0′ | L |
| T2.1 | Model language: parser, compiler, type checker | AUTHZ-01 | Backend + Architect | T2.0a | A1 | L |
| T2.2 | Relationship store, consistency tokens, watch | AUTHZ-10 | Database + Backend | T2.0a, T2.0b, T1.0d | A1 | L |
| T2.3 | Check engine: ReBAC evaluation, CEL conditions, cache | AUTHZ-03, AUTHZ-04 | Backend + Security | T2.0a | A1 | L |
| T2.4 | Cedar guardrails | AUTHZ-05 | Security | T2.0a | A1 | L |
| T2.7 | RBAC and permission catalog | AUTHZ-02, AUTHZ-29 | Backend | T2.0a | A1 | L |
| T2.16 | Model templates | AUTHZ-18 | Backend | T2.0a | A1 | L |
| T2.17 | Attribute sources (PIP) | AUTHZ-19 | Backend + Security | T2.0a, T1.0e | A1 | L |
| T2.18 | Policy import (XACML, Rego) | AUTHZ-20 | Backend | T2.0a | A1 | L |
| T2.22 | Component import and drift detection | AUTHZ-30 | Backend | T2.0a | A1 | L |
| T2.5 | Decision service, AuthZEN evaluation API, explain | AUTHZ-06, AUTHZ-08 | Backend | T2.3, T2.4, T2.0c, T1.8a | A2 | L |
| T2.6 | Search APIs | AUTHZ-07 | Backend | T2.3 (engine); T2.5 (HTTP) | A2 | L |
| T2.8 | Direct user permissions and user-to-user delegation | AUTHZ-21, AUTHZ-28 | Backend + Security | T2.4, T2.7 | A2 | L |
| T2.12 | Data filtering and field/row helpers | AUTHZ-11, AUTHZ-16 | Backend | T2.3, T2.4 | A2 | L |
| T2.9 | Group-based roles | AUTHZ-22 | Backend | T2.7, T1.1b | A2 | L |
| T2.14 | Decision logs and decision reporting from enforcement points | AUTHZ-14, AUTHZ-32 | Backend + Security | T2.5, T1.0f, T1.6b | A3 | L |
| T2.10 | Effective permissions | AUTHZ-26 | Backend | T2.8, T2.9 | A3 | L |
| T2.13 | Edge/local PDP and change propagation | AUTHZ-12, AUTHZ-33 | Backend + DevOps | T2.2, T2.5 | A3 | L |
| T2.15 | Permissions in tokens | AUTHZ-17 | Backend + Security | T2.7, T1.6a, T1.6d | A3 | L |
| T2.21 | Admin roles | AUTHZ-27 | Security | T2.5, T2.7, T1.8a | A3 | L |
| T2.11 | Policy lifecycle: tests, simulation, shadow, staged rollout, rollback | AUTHZ-09 | Backend | T2.5, T2.14 | A4 | L |
| T2.19 | UI and feature authorization | AUTHZ-23 | Frontend + Backend | T2.7, T2.13, T1.6a | A4 | L |
| T2.20 | API endpoint authorization middleware | AUTHZ-25 | SDK | T2.5, T2.14, T1.6d | A4 | L (Go, Node.js, Java, Python), T (.NET) |
| T2.23 | Wiring, AuthZEN interoperability, benchmarks, matrices | — | Backend + Test | all above | A5 | L |
| T2.24 | Reviews, security reviews and corrections | — | Reviewers + all | T2.23 | A6 | — |

### 2.1 Parallel groups

| Group | Tasks | Starts when |
|-------|-------|-------------|
| **A0** | T2.0a, T2.0b | Now (T2.0a after T1.0a's identifier kinds merge) |
| **A0′** | T2.0c | T1.0c merged (same Management OpenAPI document) |
| **A1** | T2.1, T2.2, T2.3, T2.4, T2.7, T2.16, T2.17, T2.18, T2.22 | A0 merged — runs alongside B1 G1 |
| **A2** | T2.5, T2.6, T2.8, T2.12, T2.9 | Their A1 parents; T2.5 also T2.0c and T1.8a; T2.9 also T1.1b |
| **A3** | T2.14, T2.10, T2.13, T2.15, T2.21 | Their parents; B1 dependencies as listed |
| **A4** | T2.11, T2.19, T2.20 | Their parents |
| **A5** | T2.23 | All above and B1's T1.10a (the application wiring) |
| **A6** | T2.24 | T2.23 |

### 2.2 Critical path

`T2.0a → T2.3 (check engine) → T2.5 (decision service and API, also waits for
T1.8a) → T2.14 (decision logs) → T2.11 (policy lifecycle) → T2.23 → T2.24` —
seven steps; with B1 running in parallel, T2.5's wait for T1.8a (a B1 G1
task) is not on the longer path. T2.1 (model compiler) is the second chain:
T2.3 tests against hand-written compiled models from T2.0a's types, so it does
not wait for T2.1.

## 3. Shared contracts (written by T2.0a and T2.0b)

### 3.1 Module layout (`internal/modules/authz`)

| Package | Owner | Content |
|---------|-------|---------|
| facade `authz.go`, `contracts.go`, `events.go`, `doc.go` | T2.0a (contracts, events, doc); T2.5 (`authz.go`: `Module`, `New`) | Public API |
| `internal/schema` | T2.0a | Compiled model types (below), shared by compiler, engine and edge PDP |
| `internal/dsl` | T2.1 | Lexer, parser, AST, formatter, compiler to `schema.Model` |
| `internal/store` | T2.0a (interface), T2.2 (PostgreSQL implementation, consistency tokens, watch) | Tuples |
| `internal/engine` | T2.3 | Check evaluation, conditions, cache, trace |
| `internal/guardrail` | T2.4 | Cedar |
| `internal/decision` | T2.5 | Combination, explanation, AuthZEN mapping |
| `internal/search` | T2.6 | Lookup resources, subjects, actions |
| `internal/rbac`, `internal/catalog` | T2.7 | Roles, catalog, wildcards |
| `internal/direct`, `internal/delegation` | T2.8 | Direct grants and denies, delegations |
| `internal/groupsync` | T2.9 | Identity groups to tuples |
| `internal/effective` | T2.10 | Effective permissions |
| `internal/lifecycle` | T2.11 | Tests, simulation, shadow, rollout |
| `internal/filter` | T2.12 | Partial evaluation and query rendering |
| `internal/edge` | T2.13 | Sync protocol, embedded engine |
| `internal/decisionlog` | T2.14 | Decision records and reports |
| `internal/tokenclaims` | T2.15 | Permissions in tokens |
| `internal/templates` | T2.16 | Model templates |
| `internal/pip` | T2.17 | Attribute sources |
| `internal/importer` | T2.18 | XACML and Rego import |
| `internal/snapshot` | T2.19 | UI permission snapshots |
| `internal/adminroles` | T2.21 | Admin roles |
| `internal/drift` | T2.22 | Component import, drift detection |

### 3.2 Shared internal types (T2.0a, `internal/schema`)

```go
package schema
type Model struct {
	Version    int64                 // bundle version
	Types      map[string]*Type
	Conditions map[string]*Condition
}
type Type struct {
	Name      string
	Relations map[string]*Relation  // relations and permissions together; Permission marks the latter
}
type Relation struct {
	Name       string
	Permission bool
	Direct     []SubjectRef  // allowed direct subjects; empty for computed permissions
	Rewrite    *Rewrite      // nil: direct only
}
type SubjectRef struct { Type, Relation string; Wildcard bool; Condition string }
type RewriteOp int // OpThis, OpComputed, OpTupleToUserset, OpUnion, OpIntersection, OpExclusion
type Rewrite struct {
	Op       RewriteOp
	Relation string     // OpComputed: same-object relation
	Tupleset string     // OpTupleToUserset: relation on this object…
	Computed string     // …whose subjects' relation is evaluated
	Children []*Rewrite // OpUnion, OpIntersection (n ≥ 2), OpExclusion (exactly 2: base, subtract)
}
type Condition struct { Name string; Params map[string]string /* name → CEL type */; Expr string }
type Tuple struct {
	ObjectType, ObjectID, Relation          string
	SubjectType, SubjectID, SubjectRelation string
	Condition string; ConditionContext map[string]any; ExpiresAt *time.Time
}
```

`internal/store` interface (T2.0a):

```go
type Snapshot struct{ /* opaque: xid8 snapshot text */ }
type Store interface {
	Write(ctx context.Context, tx *audit.Tx, writes, deletes []schema.Tuple, pre []Precondition) (Token, error)
	ReadForward(ctx context.Context, snap Snapshot, objType, objID, relation string) ([]schema.Tuple, error)
	ReadReverse(ctx context.Context, snap Snapshot, subjType, subjID, subjRelation string, objType, relation string) ([]schema.Tuple, error)
	Read(ctx context.Context, snap Snapshot, f Filter, p page.Request) ([]schema.Tuple, string, error)
	Snapshot(ctx context.Context, c Consistency) (Snapshot, error)
	Watch(ctx context.Context, since Token, limit int) ([]Change, Token, error)
}
type Consistency struct { Mode string /* minimize_latency | at_least_as_fresh | fully_consistent */; Token Token }
type Token string // "zk1_…" (ADR-0028)
type Precondition struct { Kind string /* must_exist | must_not_exist */; Filter Filter }
type Filter struct { ObjectType, ObjectID, Relation, SubjectType, SubjectID, SubjectRelation string }
type Change struct { Op string /* write | delete */; Tuple schema.Tuple; XID uint64 }
```

### 3.3 Configuration kinds (registered by `authz.RegisterConfig`, T2.0a, with validators from the owning tasks)

| Kind | Owner | Spec |
|------|-------|------|
| `authz.model` | T2.1 | `{dsl, compiled?}` (ADR-0005); object name `main` (active) or `main.next` (candidate, T2.11) |
| `authz.policy_set` | T2.4 | `{cedar, mode: enforce|shadow}` |
| `authz.catalog` | T2.7 | `{modules: [{key, name, components: [{key, name, actions: [key], children: [...], conditions?: {action: CEL}}]}]}` |
| `authz.role` | T2.7 | `{key, name, description, inherits: [role keys], permissions: [catalog keys or wildcards], scope: environment|organization, default: bool, admin: bool}` |
| `authz.attribute_source` | T2.17 | `{type: http|postgres, …}` |
| `authz.test_suite` | T2.11 | `{cases: [{name, request, expect, tuples?}]}` |

Validators are registered through functions defined in each owner's file
(stub pattern of B1 T1.0a: `authz/kinds.go` calls `modelValidator()`,
`policyValidator()`, `catalogValidator()`, `roleValidator()`,
`sourceValidator()`, `testSuiteValidator()`, each returning `nil` until its
owner replaces the stub file).

### 3.4 Database (T2.0b)

Schema `authz`; every table tenant- and environment-scoped with RLS (B1 T1.0b
conventions):

```sql
authz.tuples            -- ADR-0005 table and indexes exactly
authz.delegations (tenant_id, environment_id, id, delegator text NOT NULL, delegate text NOT NULL,
  kind text CHECK (kind IN ('assistant','proxy','power_of_attorney')), permissions text[] NOT NULL,
  resources text[] NOT NULL DEFAULT '{}', reason text NOT NULL, starts_at, expires_at timestamptz NULL,
  revoked_at timestamptz NULL, tuple_ids uuid[] NOT NULL, created_by text NOT NULL, created_at, version,
  PRIMARY KEY (tenant_id, id)) INDEX (tenant_id, environment_id, delegate) WHERE revoked_at IS NULL;
authz.edge_nodes (tenant_id, environment_id, id, name text NOT NULL, client_id text NOT NULL,
  registered_at, version, PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, name))
authz.reported_keys (tenant_id, environment_id, key text, source text, first_seen_at, last_seen_at,
  report_count bigint NOT NULL, PRIMARY KEY (tenant_id, environment_id, key, source))
authz.simulations (tenant_id, environment_id, id uuid /* operation */, candidate text NOT NULL,
  status text CHECK (status IN ('running','succeeded','failed')), summary jsonb NULL,
  created_at, finished_at timestamptz NULL, PRIMARY KEY (tenant_id, id))
authz.rollouts (tenant_id, environment_id, id, candidate text NOT NULL, percent smallint NOT NULL
  CHECK (percent BETWEEN 0 AND 100), shadow boolean NOT NULL, auto_rollback jsonb NOT NULL,
  status text CHECK (status IN ('active','promoted','rolled_back')), created_at, updated_at, version,
  PRIMARY KEY (tenant_id, id)) UNIQUE INDEX one_active ON (tenant_id, environment_id) WHERE status = 'active';
```

### 3.5 Audit event types (T2.0a, `authz/events.go`)

`authz.relationships_written`, `authz.relationships_deleted`,
`authz.relationships_purged` [data]; `authz.decision` (S) [authorization]
(every decision, AUTHZ-14); `authz.decision_reported` (S) [authorization]
(enforcement-point reports, AUTHZ-32); `authz.snapshot_delivered` (S)
[authorization] (UI snapshots); `authz.explained` (S), `authz.searched` (S),
`authz.filtered` (S) [authorization]; `authz.delegation_created`,
`authz.delegation_revoked`, `authz.direct_permission_granted`,
`authz.direct_permission_denied`, `authz.direct_permission_removed`,
`authz.role_assigned`, `authz.role_unassigned` [data];
`authz.edge_node_registered`, `authz.edge_node_removed`,
`authz.reported_key_recorded`, `authz.simulation_started`,
`authz.simulation_finished`, `authz.rollout_started`,
`authz.rollout_changed`, `authz.rollout_promoted`,
`authz.rollout_rolled_back`, `authz.template_applied`,
`authz.policy_imported`, `authz.components_imported` [configuration];
`authz.admin_role_assigned`, `authz.admin_role_unassigned` [data].

### 3.6 Permissions (`x-required-permission`)

Authorization API (service clients of the environment, audience
`<issuer>/access/v1`): `authz.evaluate`, `authz.search`, `authz.explain`,
`authz.filter`, `authz.relationships.read`, `authz.relationships.write`,
`authz.decisions.report`, `authz.sync`; user tokens: `authz.permissions.read`.
Management: `management.authz.read`, `management.authz.write`,
`management.authz.publish`, `management.authz.simulate`,
`management.authz.assign` (role and direct-permission assignments),
`management.authz.delegate`, `management.admin_roles.read|write`. Account
API: `account.delegations.read|write`.

## 4. Contract tasks

### T2.0a — Contracts

- **Owner:** Principal Architect (review) + Backend. **Depends on:** T1.0a
  (identifier kinds `rel`, `dec`, `dlg`, `edg`; config `Validate` hook and
  `Derived`). **Class:** L.
- **Files owned:** `internal/modules/authz/{doc.go, events.go, contracts.go, kinds.go}`
  and the six validator stub files of §3.3, `internal/modules/authz/internal/schema/`,
  `internal/modules/authz/internal/store/store.go` (interface only),
  `internal/modules/authz/authztest/` (fakes: in-memory `Store` that passes
  the store contract suite written by T2.2; builders for `schema.Model`),
  `.golangci.yml` (depguard: `github.com/cedar-policy/cedar-go` only in
  `internal/modules/authz/internal/guardrail/**` and `internal/filter/**`;
  `github.com/open-policy-agent/opa` only in `internal/importer/**`;
  `github.com/tetratelabs/wazero` only in `internal/modules/authz/internal/edge/**`
  tests), `Makefile` (`COVER_STRICT` += `internal/modules/authz`;
  `COVER_EXCLUDE` += `internal/modules/authz/authztest`, `internal/api/authzgen`).
- **Work:** §3.2 types with doc comments and `Validate()` methods for
  structural checks (unknown relation references, rewrite arity); §3.5
  events with registrations; `contracts.go` with the facade DTOs used by
  other modules and by T2.0c ports: `Subject{Type, ID, Relation string;
  Properties map[string]any}`, `Resource{Type, ID string; Properties
  map[string]any}`, `Action{Name string; Properties map[string]any}`,
  `EvaluationRequest{Subject, Action, Resource, Context map[string]any;
  Consistency store.Consistency}`, `Decision{Allowed bool; Conditional bool;
  MissingParameters []string; DecisionID ids.DecisionID; Token store.Token;
  Reasons []Reason}`, `Reason{Kind string /* relationship | role | group |
  direct | delegation | policy_permit | policy_forbid | condition */; Detail
  string; Path []string}`; `RegisterConfig` with the kinds of §3.3.
- **Acceptance:** gates pass; the in-memory store fake is usable by T2.3 tests.

### T2.0b — Schema `authz`

- **Owner:** Database. **Depends on:** B0. **Class:** L.
- **Files owned:** `internal/modules/authz/migrations.go`,
  `internal/modules/authz/internal/store/migrations/00001_authz.sql`,
  `internal/modules/authz/migrations_integration_test.go`.
- **Work:** §3.4 exactly; grants `SELECT, INSERT, UPDATE, DELETE` to both
  roles on every table (deletes only by the purge job, audited); tests as B1
  T1.0b (apply twice, `AssertRLS`, second-tenant isolation, an index-only
  plan for forward and reverse lookups checked with `EXPLAIN` in a test on
  10,000 tuples).
- **Acceptance:** gates pass.

### T2.0c — API contracts

- **Owner:** Backend. **Depends on:** T1.0c (Management document), T2.0a.
  **Class:** L.
- **Files owned:** `api/openapi/authz/openapi.yaml` (new: AuthZEN
  `/access/v1/*`, metadata `/.well-known/authzen-configuration`, Portun
  `/v1/authz/*`), `api/openapi/baseline/authz.yaml`, Management document
  additions (the B2 operations below), `internal/api/authzgen` (new),
  `internal/api/mgmtgen` (regenerated), `internal/api/authzapi/` (server
  construction, Deps ports, `UnimplementedHandler`), Management handler port
  fields for authz, per-task fixture files with pending fixtures
  (`fixtures_authz_*.go`, one per owning task), `api/openapi/openapi.go`,
  `Makefile` (`api-diff` line).
- **Work:** every operation in the B2 task tables, with complete schemas
  (AuthZEN 1.0 request and response shapes exactly; Portun extensions under
  `context` and in response `context`), permissions (§3.6) and audit
  events. The Authorization API declares `bearerAuth` (JWT from the
  environment's issuer).
- **Acceptance:** `make generate-check api-lint api-diff` and gates pass;
  matrix reports pending fixtures for the new Management operations.

## 5. Engine and feature tasks

### T2.1 — Model language

- **Features:** AUTHZ-01. **Owner:** Backend + Architect. **Depends on:**
  T2.0a. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/dsl/`,
  `internal/modules/authz/model_validator.go` (stub replacement), Management
  operations below in `internal/api/management/authz_models.go`,
  `fixtures_authz_models.go`.
- **API (internal):**
  ```go
  func Parse(src string) (*AST, []Diagnostic)
  func Compile(ast *AST, builtins Builtins) (*schema.Model, []Diagnostic)
  func Format(ast *AST) string             // canonical formatting
  func ToJSON(m *schema.Model) json.RawMessage
  func FromJSON(raw json.RawMessage) (*schema.Model, error)
  type Diagnostic struct { Line, Column int; Code, Message string; Severity string /* error | warning */ }
  ```
- **Behaviors:** grammar, built-in types, limits and compiler checks of
  ADR-0005; conditions type-checked with a CEL environment whose variables
  are the declared parameters plus `request` (map) and `now` (timestamp);
  diagnostics with positions; the validator stores `compiled` in the spec
  at publish (the config `Validate` hook may only report issues; compilation
  happens in a `config.Derived` on bundle load, the stored `compiled` is a
  cache filled by `Apply` through the Management handler); `Format` is
  idempotent; round trip `FromJSON(ToJSON(m))` equals `m`.
- **Operations** (`/v1/environments/{environment_id}/authz`):

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/authz/model` | `getAuthzModel` | management.authz.read | none |
  | PUT `/authz/model` | `putAuthzModel` | management.authz.publish (If-Match) | `config.bundle_published` (companion `config.draft_saved`) |
  | POST `/authz/model:validate` | `validateAuthzModel` | management.authz.read | none |
  | POST `/authz/model:format` | `formatAuthzModel` | management.authz.read | none |

  **Resources:** Model `{dsl, compiled, version, published_at}`;
  ValidateResult `{valid, diagnostics[{line, column, code, message, severity}]}`.
- **Tests:** grammar table (every production, precedence of `but not`),
  error positions, every compiler check, limits, the plan 04 §5.2 example
  compiles, golden JSON, fuzz `Parse` and `FromJSON` (no panics, formatted
  output re-parses to the same AST). `// Covers: AUTHZ-01`.
- **Acceptance:** gates pass.

### T2.2 — Relationship store, consistency tokens and watch

- **Features:** AUTHZ-10. **Owner:** Database + Backend. **Depends on:**
  T2.0a, T2.0b, T1.0d. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/internal/store/` (all but
  `store.go`), `internal/modules/authz/authztest/storecontract.go`,
  `internal/modules/authz/relationships.go` (facade methods below),
  `internal/api/authzapi/relationships.go`, `fixtures_authz_relationships.go`.
- **Facade:**
  ```go
  func (m *Module) WriteRelationships(ctx context.Context, writes, deletes []schema.Tuple, pre []store.Precondition) (store.Token, error)
  func (m *Module) ReadRelationships(ctx context.Context, f store.Filter, c store.Consistency, p page.Request) ([]schema.Tuple, string, store.Token, error)
  func (m *Module) WatchRelationships(ctx context.Context, since store.Token, limit int) ([]store.Change, store.Token, error)
  func (m *Module) RunPurge(ctx context.Context) error // soft-deleted tuples older than the window, audited batches
  ```
- **Behaviors:** ADR-0005 storage and ADR-0028 tokens in full; writes
  validated against the published model (type and relation exist, subject
  type allowed by `Direct`, condition declared with bound parameters of the
  right CEL types) → `validation_failed` with pointers `/writes/<i>/…`;
  at most 1,000 writes and deletes per request; preconditions evaluated in
  the same transaction (`precondition_failed`); writing a tuple that is
  already live is idempotent (no new row); every write request records one
  `authz.relationships_written` listing the new rows (an empty list with
  details `unchanged: <n>` when nothing changed) and, for deletes, one
  `authz.relationships_deleted`; outbox event
  `evt.authz.changed` (tenant, environment, xid) after each write; watch per
  ADR-0028 (snapshot difference, ordered by xid, `limit` ≤ 1,000).
- **Operations** (Authorization API):

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | POST `/v1/authz/relationships:write` | `writeRelationships` | authz.relationships.write | `authz.relationships_written` (companion `authz.relationships_deleted`) |
  | POST `/v1/authz/relationships:read` | `readRelationships` | authz.relationships.read | none |
  | GET `/v1/authz/relationships:watch` | `watchRelationships` | authz.relationships.read | none |

  **Resources:** Tuple `{object: {type, id}, relation, subject: {type, id,
  relation?}, condition?: {name, context}, expires_at?}`; Write `{writes[],
  deletes[], preconditions[{kind, filter}]}` → `{consistency_token}`;
  Read `{filter, consistency?}` → `{tuples[], next_page_token,
  consistency_token}`; Watch query `since`, `limit` → `{changes[{op, tuple,
  token}], next_token}` (long poll up to 30 s when empty).
- **Tests:** store contract suite (also run against the `authztest`
  in-memory fake), consistency modes (a write then `at_least_as_fresh` read
  sees it; a forged or foreign token rejected; an old token degrades to
  full consistency), concurrent writers, watch completeness under
  concurrent commits (no change missed or duplicated across 10,000 random
  writes), purge audited, RLS and environment isolation, reconciliation,
  fuzz token decoding. `// Covers: AUTHZ-10`.
- **Acceptance:** gates pass.

### T2.3 — Check engine

- **Features:** AUTHZ-03, AUTHZ-04. **Owner:** Backend + Security.
  **Depends on:** T2.0a. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/internal/engine/`,
  `internal/modules/authz/authztest/engine.go`.
- **API (internal):**
  ```go
  type Engine struct{ /* … */ }
  func New(st store.Store, cache Cache, clock func() time.Time, limits Limits) *Engine
  type CheckRequest struct { Model *schema.Model; Programs *Programs; Object schema.Ref; Permission string; Subject schema.SubjectRef; SubjectID string; Context map[string]any; Snapshot store.Snapshot }
  type CheckResult struct { Allowed, Conditional bool; Missing []string; Trace *Trace }
  func (e *Engine) Check(ctx context.Context, r CheckRequest) (CheckResult, error)
  func CompilePrograms(m *schema.Model) (*Programs, error) // CEL programs per condition, cost limit 100,000
  type Trace struct { Node string; Kind string; Result string; Children []*Trace; Tuple *schema.Tuple; Condition *ConditionTrace }
  type Limits struct { MaxDepth, MaxFanOut, MaxConcurrency int; Timeout time.Duration }
  ```
- **Behaviors:** ADR-0005 evaluation exactly (direct, userset subjects,
  wildcards `type:*`, computed, tuple-to-userset, union with bounded
  concurrency and short-circuit, intersection, exclusion, conditions with
  `conditional` results and missing parameters, expiry, depth 25 →
  `resolution_too_complex` error, fan-out limit, cycle detection via the
  visited set of (object, relation, subject)); cache keyed per ADR-0005 in
  an in-process LRU (size per tenant from settings, default 100,000
  entries), entries tagged with the snapshot watermark; a trace node per
  evaluated branch (bounded to 1,000 nodes; truncated flag).
- **Tests:** semantics suite ported from the public OpenFGA and SpiceDB
  documentation examples (each test names its source section), the plan 04
  §5.2 model with documents and folders, nested groups, wildcards,
  intersections and exclusions, conditions (`not_expired`, IP ranges with
  `ipaddress`), missing parameters, expiry with synctest, cycles, limits;
  property tests with `rapid` (union is commutative; adding a tuple never
  removes access for models without exclusion; a check equals a brute-force
  reference evaluator on random small graphs); benchmark the ADR-0005
  reversal gate (depth 6, 10 million tuples, warm cache p99 < 10 ms) with
  PostgreSQL in a container and record the result. `// Covers: AUTHZ-03,
  AUTHZ-04`.
- **Acceptance:** gates pass; benchmark result recorded; if the gate fails,
  stop and escalate (ADR-0005 reversal).

### T2.4 — Cedar guardrails

- **Features:** AUTHZ-05. **Owner:** Security. **Depends on:** T2.0a.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/internal/guardrail/`,
  `internal/modules/authz/policy_validator.go`,
  `internal/api/management/authz_policies.go`, `fixtures_authz_policies.go`.
- **Dependencies:** `github.com/cedar-policy/cedar-go` v1.9.4 (Apache-2.0).
- **API (internal):**
  ```go
  type Set struct{ /* compiled policy sets of a bundle */ }
  func Compile(sets map[string]PolicySetSpec, schema *schema.Model, catalogActions []string) (*Set, []Diagnostic)
  type Input struct { Principal, Resource EntityRef; Action string; Context map[string]any; Attributes AttributeBag }
  type Result struct { Permit, Forbid bool; PermitPolicies, ForbidPolicies, ShadowForbid []string; Errors []string }
  func (s *Set) Evaluate(ctx context.Context, in Input) (Result, error) // 20 ms budget, fail closed
  ```
- **Behaviors:** ADR-0029 in full (schema generation from the model and
  catalog, validation at publish, entity construction, deny overrides,
  shadow mode, system set `system/direct-deny` reserved for T2.8, limits).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/authz/policy-sets` | `listPolicySets` | management.authz.read | none |
  | PUT `/authz/policy-sets/{name}` | `putPolicySet` | management.authz.publish (If-Match) | `config.bundle_published` (companion `config.draft_saved`) |
  | DELETE `/authz/policy-sets/{name}` | `deletePolicySet` | management.authz.publish (reason required) | `config.object_archived` (companion `config.bundle_published`) |
  | POST `/authz/policy-sets:validate` | `validatePolicySet` | management.authz.read | none |
- **Tests:** plan 04 §5.2 guardrails (AAL < 2 forbids delete; risk ≥ 80
  forbids everything), separation of duties (creator cannot approve), time
  windows, IP ranges, shadow policies never change decisions, schema
  validation errors, timeout fails closed, fuzz policy text parsing through
  the wrapper. `// Covers: AUTHZ-05`.
- **Acceptance:** gates pass.

### T2.5 — Decision service, AuthZEN evaluation API and explain

- **Features:** AUTHZ-06, AUTHZ-08. **Owner:** Backend. **Depends on:**
  T2.3, T2.4, T2.0c; HTTP authentication T1.8a. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/authz.go` (`Module`, `Deps`,
  `New`), `internal/modules/authz/decide.go`, `internal/decision/`,
  `internal/api/authzapi/evaluation.go`, `explain.go`, `metadata.go`,
  `fixtures_authz_decisions.go`.
- **Facade:**
  ```go
  type Deps struct { DB *db.DB; Auditor *audit.Auditor; Config *config.Module; Valkey *valkey.Client; Keystore *keystore.Store; PIP AttributeResolver /* T2.17, may be nil */; DecisionLog DecisionRecorder /* T2.14; nil = Auditor.Emit directly */; Clock func() time.Time; Logger *slog.Logger }
  func New(d Deps) (*Module, error)
  func (m *Module) Evaluate(ctx context.Context, r EvaluationRequest) (Decision, error)
  func (m *Module) EvaluateBatch(ctx context.Context, defaults EvaluationRequest, items []EvaluationRequest, semantic string) ([]Decision, error)
  func (m *Module) Explain(ctx context.Context, r EvaluationRequest) (Decision, Explanation, error)
  type Explanation struct { Decision string; Grants []Reason; Conditions []ConditionResult; Guardrails []PolicyMatch; Trace json.RawMessage; Truncated bool }
  ```
- **Behaviors:** mapping AuthZEN → model: `resource.type`/`id` → object,
  `action.name` → permission (a model permission name, or a catalog key
  `module:component:action`, T2.7), `subject.type`/`id` (+
  `subject.properties.relation` for usersets); flow of plan 07 §2.1:
  tenant and environment from the credential and host; snapshot per
  consistency; PIP enrichment (T2.17) when configured; engine check;
  guardrails; combination ADR-0029; decision ID (`dec_…`); every decision
  recorded (`authz.decision` through the decision recorder, strict: if it
  cannot be recorded the API answers 503 and the facade returns
  `unavailable` — no unrecorded decision); response `{decision, context:
  {decision_id, consistency_token, reason_admin?: {…}}}` (AuthZEN
  `context`); batch semantics `execute_all` (default),
  `deny_on_first_deny`, `permit_on_first_permit` (AuthZEN 1.0 §7);
  explanation per plan 07 §2.2 (grants with their path, conditions with
  values, guardrails matched; personal attribute values replaced by their
  fingerprint unless the caller holds `authz.explain` and the environment
  setting `authz.explain.reveal_attributes` is true); metadata document
  `/.well-known/authzen-configuration` (`policy_decision_point`,
  `access_evaluation_endpoint`, `access_evaluations_endpoint`,
  `search_subject_endpoint`, `search_resource_endpoint`,
  `search_action_endpoint`).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | POST `/access/v1/evaluation` | `evaluation` | authz.evaluate | `authz.decision` |
  | POST `/access/v1/evaluations` | `evaluations` | authz.evaluate | `authz.decision` (one per item) |
  | POST `/v1/authz/explain` | `explain` | authz.explain | `authz.explained` (companion `authz.decision`) |
  | GET `/.well-known/authzen-configuration` | `authzenConfiguration` | public | none |

  (`public` is allowed in this document for the metadata operation only;
  T2.0c extends the B1 `apimw` rule accordingly.)
- **Tests:** AuthZEN request and response conformance (every example of
  the AuthZEN 1.0 specification), batch semantics, consistency tokens end to
  end, decision always recorded (spool full → 503), explanation content for
  role, group, relationship, condition and forbid cases, isolation (a
  client of another environment gets 401), benchmark evaluation p99 with a
  warm cache. `// Covers: AUTHZ-06, AUTHZ-08`.
- **Acceptance:** gates pass.

### T2.6 — Search APIs

- **Features:** AUTHZ-07. **Owner:** Backend. **Depends on:** T2.3 (engine
  part), T2.5 (HTTP). **Class:** L.
- **Files owned:** `internal/modules/authz/internal/search/`,
  `internal/modules/authz/search.go`, `internal/api/authzapi/search.go`,
  `fixtures_authz_search.go`.
- **Behaviors:** "what can subject X access" = lookup resources: reverse
  expansion from the subject through the model's rewrite graph (reverse
  index of which relations can reach which), candidates verified with
  `Check` (so conditions and guardrails apply), streamed in pages of up to
  1,000 with a continuation token bound to the snapshot; "who can access
  resource Y" = lookup subjects: forward expansion to leaf subjects of the
  requested type, wildcard reported as `{"type": "user", "id": "*"}`;
  "which actions" = every permission of the resource type checked. Every
  search is recorded (`authz.searched` (S)) and every returned item is a
  decision (recorded in aggregate: one `authz.decision` per search with the
  count and the snapshot, details listing up to 1,000 IDs; documented in
  plan 13 terms as the decision record of a search).
- **Operations:** POST `/access/v1/search/subject` (`searchSubjects`),
  `/access/v1/search/resource` (`searchResources`), `/access/v1/search/action`
  (`searchActions`); permission `authz.search`; audit `authz.searched`
  (companion `authz.decision`). AuthZEN 1.0 §8 request/response shapes
  with `page {token, limit}`.
- **Tests:** results equal brute force over random graphs (property test),
  pagination stability under concurrent writes (snapshot-bound tokens),
  conditions and guardrails filter results, limits. `// Covers: AUTHZ-07`.
- **Acceptance:** gates pass; 10,000-result search under 1 s with warm
  cache (benchmark recorded).

### T2.7 — RBAC and permission catalog

- **Features:** AUTHZ-02, AUTHZ-29. **Owner:** Backend. **Depends on:**
  T2.0a. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/rbac/`, `internal/catalog/`,
  `internal/modules/authz/catalog_validator.go`, `role_validator.go`,
  `internal/modules/authz/rbac.go`, `internal/api/management/authz_roles.go`,
  `authz_catalog.go`, `fixtures_authz_rbac.go`.
- **Behaviors:** catalog keys `module:component[.sub…]:action`, modules
  `ui`, `api`, `ai`, `mcp`, `data` and custom (`^[a-z][a-z0-9-]{0,31}$`),
  components nested with dots, actions per component; wildcards `*` in the
  component path or action (`api:invoices:*`, `ui:billing.*:view`) with
  an impact view listing the concrete keys covered today; conditions per
  action (CEL, compiled into model conditions); built-in model fragment
  (added by the compiler when a catalog is published): types `role`
  (relations `assignee: [user, group#member, service]`, `parent: [role]`
  for inheritance) and `permission` (relation `granted: [role#assignee,
  user, group#member, service]` and the computed wildcard ancestry, so a
  grant on `api:invoices:*` covers `api:invoices:approve`); roles
  (`authz.role` objects) compile to tuples `permission:<key>#granted@role:<role>#assignee`
  maintained by a reconciler on publish (audited batches); role hierarchy
  through `inherits` (cycle check); organization-scoped roles: role objects
  with `scope: organization` are assigned per organization as
  `role:<org id>/<role key>` (organizations arrive in B3; until then the
  scope is accepted and tested with synthetic organization IDs); default
  roles assigned to new users through the `evt.identity.user_created`
  consumer; per-tenant custom roles; checking a catalog key through
  AuthZEN `action.name` = key, `resource` optional (module-level checks use
  `resource {type: "permission", id: key}` implicitly).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/authz/catalog` | `getAuthzCatalog` | management.authz.read | none |
  | PUT `/authz/catalog` | `putAuthzCatalog` | management.authz.publish (If-Match) | `config.bundle_published` (companion `config.draft_saved`) |
  | POST `/authz/catalog:impact` | `catalogImpact` | management.authz.read | none |
  | GET `/authz/roles` | `listRoles` | management.authz.read | none |
  | PUT `/authz/roles/{role_key}` | `putRole` | management.authz.publish (If-Match) | `config.bundle_published` (companions `config.draft_saved`, `authz.relationships_written`) |
  | DELETE `/authz/roles/{role_key}` | `deleteRole` | management.authz.publish (reason required) | `config.object_archived` (companions `config.bundle_published`, `authz.relationships_deleted`) |
  | GET `/users/{user_id}/role-assignments` | `listUserRoleAssignments` | management.authz.read | none |
  | POST `/users/{user_id}/role-assignments` | `assignUserRole` | management.authz.assign | `authz.role_assigned` |
  | DELETE `/users/{user_id}/role-assignments/{role_key}` | `unassignUserRole` | management.authz.assign | `authz.role_unassigned` |
- **Tests:** wildcard coverage and impact table, inheritance, cycles,
  condition on an action, default roles, custom roles, organization-scoped
  role with synthetic organization, plan 14 §2 example (Acme roles) end to
  end through the engine. `// Covers: AUTHZ-02, AUTHZ-29`.
- **Acceptance:** gates pass.

### T2.8 — Direct user permissions and user-to-user delegation

- **Features:** AUTHZ-21, AUTHZ-28. **Owner:** Backend + Security.
  **Depends on:** T2.4, T2.7. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/direct/`,
  `internal/delegation/`, `internal/modules/authz/direct.go`, `delegation.go`,
  `internal/api/management/authz_direct.go`, `authz_delegations.go`,
  `internal/api/account/delegations.go`, `fixtures_authz_direct.go`.
- **Behaviors:** direct grant = tuple `permission:<key>#granted@user:<id>`
  (or on a resource relation), optional expiry; explicit deny = a generated
  Cedar `forbid` in `system/direct-deny` (`forbid (principal ==
  User::"<id>", action in [...], resource);`) regenerated and published on
  change (ADR-0029); a deny wins over every grant. Delegation: a delegator
  grants a delegate a subset of the delegator's own permissions (checked at
  creation and, for kind `proxy` and `power_of_attorney`, re-checked at
  evaluation through a condition that the delegator still holds the
  permission), kinds `assistant` (act on the delegator's resources),
  `proxy` (act as the delegator for listed actions), `power_of_attorney`
  (proxy with a mandatory end date and reason), time-bound and revocable;
  tuples `delegation:<dlg id>#delegate@user:<delegate>` plus model support
  through the built-in type `delegation` (relations `delegate`,
  `delegator`, `permits`), recorded in `authz.delegations`; evaluation
  explanations name the delegation; users manage their own delegations
  through the Account API.
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/users/{user_id}/direct-permissions` | `listDirectPermissions` | management.authz.read | none |
  | POST `/users/{user_id}/direct-permissions` | `grantDirectPermission` | management.authz.assign | `authz.direct_permission_granted` |
  | POST `/users/{user_id}/direct-permissions:deny` | `denyDirectPermission` | management.authz.assign (reason required) | `authz.direct_permission_denied` (companion `config.bundle_published`) |
  | DELETE `/users/{user_id}/direct-permissions/{permission_key}` | `removeDirectPermission` | management.authz.assign | `authz.direct_permission_removed` |
  | GET `/delegations` | `listDelegations` | management.authz.read | none |
  | POST `/delegations` | `createDelegation` | management.authz.delegate | `authz.delegation_created` |
  | DELETE `/delegations/{delegation_id}` | `revokeDelegation` | management.authz.delegate | `authz.delegation_revoked` |

  Account API: GET/POST `/v1/me/delegations`, DELETE
  `/v1/me/delegations/{delegation_id}` (`listMyDelegations`,
  `createMyDelegation`, `revokeMyDelegation`; `account.delegations.read|write`).
- **Tests:** grant without role, deny beats role and group grants, expiry,
  delegation subset rule, proxy re-check after the delegator loses the
  permission, power of attorney requires end date, revocation immediate.
  `// Covers: AUTHZ-21, AUTHZ-28`.
- **Acceptance:** gates pass.

### T2.9 — Group-based roles

- **Features:** AUTHZ-22. **Owner:** Backend. **Depends on:** T2.7, T1.1b.
  **Class:** L.
- **Files owned:** `internal/modules/authz/internal/groupsync/`,
  `internal/modules/authz/groupsync.go`,
  `internal/api/management/authz_group_roles.go`, `fixtures_authz_groups.go`.
- **Behaviors:** identity group memberships mirrored as tuples
  `group:<grp id>#member@user:<usr id>` and `group:<a>#member@group:<b>#member`
  (nested), kept in sync by a consumer of `evt.identity.group_*` events
  (static and rule-based members) and a full reconcile on demand and daily
  (`RunGroupSync`), each batch audited; roles assigned to groups
  (`role:<r>#assignee@group:<g>#member`); members inherit through the engine.
- **Operations:** GET/POST `/groups/{group_id}/role-assignments`, DELETE
  `/groups/{group_id}/role-assignments/{role_key}`
  (`listGroupRoleAssignments`, `assignGroupRole`, `unassignGroupRole`;
  management.authz.read / assign; `authz.role_assigned` /
  `authz.role_unassigned`).
- **Tests:** a member of a nested group inherits; removal propagates within
  one event; dynamic-group membership change propagates; reconcile repairs
  drift. `// Covers: AUTHZ-22`.
- **Acceptance:** gates pass.

### T2.10 — Effective permissions

- **Features:** AUTHZ-26. **Owner:** Backend. **Depends on:** T2.8, T2.9.
  **Class:** L.
- **Files owned:** `internal/modules/authz/internal/effective/`,
  `internal/modules/authz/effective.go`,
  `internal/api/management/authz_effective.go`, `fixtures_authz_effective.go`.
- **Behaviors:** for a user: every catalog permission and every model
  permission on requested resource types the user holds, each with every
  source (direct, role, group, organization, relationship, delegation) and
  the path, and any guardrail that would deny it in the given context
  (default context: now, AAL from the user's last session); for a resource:
  every subject with each permission and source; computed with the search
  engine plus explanations; paginated.
- **Operations:** GET `/users/{user_id}/effective-permissions`
  (`getUserEffectivePermissions`), POST `/authz/effective-permissions:resource`
  (`getResourceEffectivePermissions`); management.authz.read;
  `authz.searched` (S) because they reveal access across the directory.
- **Tests:** sources table (one fixture per source kind), denial shown,
  pagination. `// Covers: AUTHZ-26`.
- **Acceptance:** gates pass.

### T2.11 — Policy lifecycle

- **Features:** AUTHZ-09. **Owner:** Backend. **Depends on:** T2.5, T2.14.
  **Class:** L.
- **Files owned:** `internal/modules/authz/internal/lifecycle/`,
  `internal/modules/authz/lifecycle.go`, `test_suite_validator.go`,
  `internal/api/management/authz_lifecycle.go`, `fixtures_authz_lifecycle.go`.
- **Behaviors:** versioning and rollback are the config module's (models
  and policy sets are configuration objects; rollback through B0's
  `rollbackConfigObject`); policy unit tests: `authz.test_suite` objects
  (cases with request, expected decision and optional fixture tuples
  evaluated in an isolated in-memory store) run on demand and as a publish
  gate (a failing suite blocks `putAuthzModel` and `putPolicySet` with
  `validation_failed` naming the cases); what-if simulation: replays the
  decisions recorded in the last N hours (default 24, max 168) from the
  audit store (`authz.decision` events of the environment) against a
  candidate model and policies (draft objects), reports counts and samples
  of changed decisions (allow→deny, deny→allow) as a long-running operation
  (`202`, `authz.simulations`); shadow mode: a candidate (`main.next`,
  policy sets with `mode: shadow`) evaluated beside the active one on live
  traffic, differences counted per minute (metric and sampled
  `authz.decision` details `shadow_diff`); staged rollout: `authz.rollouts`
  with `percent` of subjects (deterministic hash of subject ID) evaluated
  with the candidate, auto rollback when the candidate's deny rate exceeds
  the active one's by more than `auto_rollback.max_deny_rate_delta`
  (default 5 percentage points over 5 minutes, minimum 100 decisions),
  promote (candidate published as `main`) or roll back, all audited.
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | POST `/authz/tests:run` | `runAuthzTests` | management.authz.read | none |
  | POST `/authz/simulations` | `startSimulation` | management.authz.simulate | `authz.simulation_started` |
  | GET `/authz/simulations/{simulation_id}` | `getSimulation` | management.authz.read | none |
  | POST `/authz/rollouts` | `startRollout` | management.authz.publish | `authz.rollout_started` |
  | PATCH `/authz/rollouts/{rollout_id}` | `updateRollout` | management.authz.publish (If-Match) | `authz.rollout_changed` |
  | POST `/authz/rollouts/{rollout_id}:promote` | `promoteRollout` | management.authz.publish | `authz.rollout_promoted` (companion `config.bundle_published`) |
  | POST `/authz/rollouts/{rollout_id}:rollback` | `rollbackRollout` | management.authz.publish (reason required) | `authz.rollout_rolled_back` |
- **Tests:** test suite gate blocks publish, simulation counts on recorded
  decisions, shadow differences, rollout percentage determinism, auto
  rollback with synctest, promote and rollback. `// Covers: AUTHZ-09`.
- **Acceptance:** gates pass.

### T2.12 — Data filtering and field/row helpers

- **Features:** AUTHZ-11, AUTHZ-16. **Owner:** Backend. **Depends on:**
  T2.3, T2.4. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/filter/`,
  `internal/modules/authz/filter.go`, `internal/api/authzapi/filter.go`,
  `fixtures_authz_filter.go`, `sdk/go/authz/filter/` and
  `sdk/js/packages/authz/src/filter/` (helpers, see deviation D3).
- **Behaviors:** partial evaluation of "subject S may `<permission>` on
  resources of type T": the engine expands the subject side completely and
  leaves the resource ID (and resource attributes used by conditions and
  Cedar `when` clauses via `x/exp/batch`) symbolic, producing a filter AST
  (`or`/`and`/`not`, `id in [...]`, `attr op value`, `relation-of`
  references to IDs reachable through parent relations, resolved to ID
  lists bounded at 10,000 or to a `join` hint); renderers: SQL (PostgreSQL
  dialect; parameterized `WHERE` fragment with a column mapping supplied by
  the caller, never string-concatenated values), Elasticsearch/OpenSearch
  (query DSL `bool` query), MongoDB (filter document); `unsatisfiable`
  (deny all) and `unconditional` (allow all) shortcuts. Field and row
  helpers: Go package `sdk/go/authz/filter` (apply a filter to `database/sql`
  queries; `Mask(record, fieldPermissions)` removing fields whose `data:<type>.<field>:view`
  permission is denied, using one batch evaluation) and the TypeScript
  equivalent (`applyFilter` for Prisma-style `where` objects, `maskFields`).
- **Operations:** POST `/v1/authz/filter` (`filter`, authz.filter,
  `authz.filtered` (S)); body `{subject, permission, resource_type,
  target: sql|elasticsearch|mongodb|ast, mapping: {id: "<column>",
  attributes: {name: "<column>"}}, context}` → `{kind:
  unconditional|unsatisfiable|conditional, ast?, rendered?, parameters?}`.
- **Tests:** for random graphs, rows selected by the rendered SQL in a real
  PostgreSQL table equal the rows allowed by `Check` (property test);
  OpenSearch and MongoDB renderers against golden queries (rendering only:
  class L; executing them needs those stores, which are not part of B2's
  verification — goldens are compared with the vendors' documented
  syntax); masking helpers in Go and TypeScript. `// Covers: AUTHZ-11,
  AUTHZ-16`.
- **Acceptance:** gates pass; `make sdk-go-test sdk-js-test` pass.

### T2.13 — Edge/local PDP and change propagation

- **Features:** AUTHZ-12, AUTHZ-33. **Owner:** Backend + DevOps.
  **Depends on:** T2.2, T2.5. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/edge/`,
  `internal/modules/authz/edge.go`, `cmd/edge-pdp/`, `internal/app/edgepdp/`,
  `deploy/docker/edge-pdp.Dockerfile`, `internal/api/authzapi/sync.go`,
  `fixtures_authz_sync.go`, `sdk/go/authz/embedded/`, `wasm/edge-pdp/`
  (WASI build), Makefile targets `edge-pdp`, `wasm`.
- **Dependencies:** `github.com/tetratelabs/wazero` v1.12.0 (Apache-2.0;
  tests of the WASI build only).
- **Behaviors:** sync protocol: `GET /v1/authz/sync/snapshot` (model,
  compiled policies, catalog and all live tuples of the environment as a
  streamed, gzip-compressed JSON-lines document with its consistency
  token), then `GET /v1/authz/relationships:watch` and bundle notifications
  (`GET /v1/authz/sync/bundle?since=<version>`); the edge applies changes
  in order, tracks its watermark and serves AuthZEN `evaluation`,
  `evaluations` and `search` locally (same `engine` and `guardrail`
  packages), forwarding to the central PDP on a token newer than its
  watermark or when it is stale (> `authz.edge.max_staleness_seconds`,
  default 30); it records decisions through its own local spool and ships
  them as reports (T2.14 endpoint); deployables: `cmd/edge-pdp` (sidecar,
  HTTP on a Unix socket or TCP, distroless image), `sdk/go/authz/embedded`
  (in-process library), `wasm/edge-pdp` (GOOS=wasip1 build with
  `//go:wasmexport` functions `evaluate(ptr, len) → (ptr, len)` over JSON,
  data loaded by the host). Change propagation (AUTHZ-33): the central
  PDP's caches invalidate on watch events immediately; edge targets 5 s;
  SDK caches and UI snapshots 30 s through a server-sent-events stream
  `GET /v1/authz/changes` (per subject or per environment, with the
  token); propagation delay measured per tenant (metric
  `portun_authz_propagation_seconds` with the stage label `pdp|edge|sdk`,
  from the change's commit time to application) and an alert rule in
  `deploy/` when p99 exceeds the target; edge nodes registered
  (`authz.edge_nodes`) with heartbeats in Valkey.
- **Operations:** GET `/v1/authz/sync/snapshot` (`syncSnapshot`), GET
  `/v1/authz/sync/bundle` (`syncBundle`), GET `/v1/authz/changes`
  (`changeStream`), all `authz.sync`, audit none (reads of the
  environment's authorization data by a registered edge client; recorded
  as `authz.searched` (S) for the snapshot); Management: GET/POST
  `/authz/edge-nodes`, DELETE `/authz/edge-nodes/{edge_node_id}`
  (management.authz.read|write; `authz.edge_node_registered|removed`).
- **Tests:** edge equals central on random workloads (property test over
  the same snapshot), watermark forwarding, staleness fallback, propagation
  within 5 s in an integration test with the sidecar process, SSE stream
  delivers within 30 s, embedded library check p99 < 1 ms (benchmark,
  in-memory data), WASI build evaluated through wazero and through Node.js
  (`node --experimental-wasi-unstable-preview1`, Node 26.13.1 from
  ADR-0019's toolchain). `// Covers: AUTHZ-12, AUTHZ-33`.
- **Acceptance:** gates pass; image builds; benchmarks recorded.

### T2.14 — Decision logs and decision reporting

- **Features:** AUTHZ-14, AUTHZ-32. **Owner:** Backend + Security.
  **Depends on:** T2.5, T1.0f, T1.6b. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/internal/decisionlog/`,
  `internal/modules/authz/decisionlog.go`, `internal/api/authzapi/reports.go`,
  `fixtures_authz_reports.go`, `sdk/go/authz/report/`,
  `sdk/js/packages/authz/src/report/`.
- **Behaviors:** every decision (central, edge, search, filter) is one
  `authz.decision` audit event through the spool with group commit (T1.0f):
  subject, action, resource, context digest (personal values fingerprinted),
  decision, reasons, policy IDs, model and bundle version, consistency
  token, explanation reference (decision ID; the full trace is recorded only
  when `Explain` ran); strict mode (an unrecordable decision is refused);
  SIEM and analytics streaming reuse the audit pipeline (B7 adds sinks).
  Reports from enforcement points (AUTHZ-32): `POST /v1/authz/decisions:report`
  accepts batches (≤ 1,000) of decisions made by SDKs, gateways and edge
  PDPs (including checks answered from token claims), authenticated by the
  reporting client, each validated and recorded as
  `authz.decision_reported` with the reporter's client ID; the endpoint
  answers only after the batch is on the spool; SDK reporters (Go,
  TypeScript) batch every 1 s or 100 decisions, persist unsent batches to
  disk (Go) or retry with backoff (TypeScript), and never drop silently
  (a counter of dropped reports is exposed and reported on the next
  successful call).
- **Operations:** POST `/v1/authz/decisions:report` (`reportDecisions`,
  authz.decisions.report, `authz.decision_reported`).
- **Tests:** a decision cannot be returned without its record (spool
  failure injection), throughput benchmark with group commit, report
  validation, SDK reporter batching and retry, records verified in the audit
  chain. `// Covers: AUTHZ-14, AUTHZ-32`.
- **Acceptance:** gates pass.

### T2.15 — Permissions in tokens

- **Features:** AUTHZ-17. **Owner:** Backend + Security. **Depends on:**
  T2.7, T1.6a, T1.6d. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/tokenclaims/`,
  `internal/modules/authz/tokenclaims.go`,
  `internal/modules/oauth/internal/token/claims_hook.go` (the hook
  interface and its call in the minter; agreed with T1.6a's owner through a
  contract correction before this task starts).
- **Behaviors:** API resources choose claims (`oauth.api_resource` spec
  gains `authorization_claims: {roles: bool, permissions: {modules: [..],
  max: 100}}`, added through a contract correction to T1.6f's kind);
  at token issuance the oauth minter calls the hook
  `func Claims(ctx, user ids.UserID, clientID, resource string) (map[string]any, error)`
  which returns `roles` (role keys assigned directly or through groups) and
  `permissions` (catalog keys of the listed modules the user holds, without
  resource-specific grants); size control: if the claims exceed `max` keys or
  4 KiB, `permissions` is replaced by `permissions_overflow: true` (clients
  must then ask the PDP); every token with such claims records the claim
  digest in `token.issued` details.
- **Tests:** claims content, overflow, groups, updates visible in the next
  token. `// Covers: AUTHZ-17`.
- **Acceptance:** gates pass.

### T2.16 — Model templates

- **Features:** AUTHZ-18. **Owner:** Backend. **Depends on:** T2.0a (T2.1 to
  validate templates in tests). **Class:** L.
- **Files owned:** `internal/modules/authz/internal/templates/` (embedded
  template files), `internal/modules/authz/templates.go`,
  `internal/api/management/authz_templates.go`, `fixtures_authz_templates.go`.
- **Templates:** `saas-rbac` (multi-tenant SaaS: organization, roles
  admin/member/viewer, catalog skeleton), `document-sharing` (folders,
  documents, owner/editor/viewer, link sharing with wildcard), `org-team-repo`
  (organization, team, repository with nested teams), `healthcare-consent`
  (patient, practitioner, proxy, consent with expiry conditions and a
  break-glass guardrail), `bank-accounts` (account holders, mandates with
  amount limits as conditions, joint accounts requiring both). Each
  template = DSL + catalog + roles + policy sets + test suite + sample
  tuples.
- **Operations:** GET `/authz/templates` (`listAuthzTemplates`,
  management.authz.read, none), POST `/authz/templates/{template}:apply`
  (`applyAuthzTemplate`, management.authz.publish, `authz.template_applied`
  with companions `config.draft_saved` — templates create drafts, they never
  publish).
- **Tests:** every template compiles and its own test suite passes in the
  engine. `// Covers: AUTHZ-18`.
- **Acceptance:** gates pass.

### T2.17 — Attribute sources (PIP)

- **Features:** AUTHZ-19. **Owner:** Backend + Security. **Depends on:**
  T2.0a, T1.0e. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/pip/`,
  `internal/modules/authz/pip.go`, `source_validator.go`,
  `internal/api/management/authz_sources.go`, `fixtures_authz_sources.go`.
- **Kind `authz.attribute_source`:** `{name, applies_to: {subject_types: [],
  resource_types: []}, type: http|postgres, ttl_seconds (1–86,400), timeout_ms
  (≤ 2,000), on_error: deny|ignore, http: {url_template
  ("https://hr.example/people/{subject.id}"), method: GET|POST,
  headers: {name: value or "${secret:<name>}"}, response_mapping: {attr:
  JSONPath subset}}, postgres: {dsn_secret, query (one parameterized
  SELECT returning one row), parameters: [subject.id|resource.id|…],
  column_mapping}}`. Secrets referenced by name are stored encrypted in the
  config spec through `keystore`-wrapped values (`${secret:…}` resolved at
  call time).
- **Behaviors:** fetch before guardrails and conditions, only the
  attributes the compiled conditions and policies reference; HTTP through
  `egress`; PostgreSQL through a separate pgx pool per source with
  `default_transaction_read_only=on`, statement timeout = `timeout_ms`, at
  most 4 connections, the query validated at publish to be a single
  `SELECT` (parsed by PostgreSQL with `PREPARE` against the target at
  validation time when reachable, otherwise a lexical check); results cached
  in Valkey (`t:…:authz:pip:<source>:<digest>`, sealed) for `ttl_seconds`;
  `on_error: deny` makes the decision deny with reason `attribute_source_unavailable`.
- **Operations:** GET/PUT/DELETE `/authz/attribute-sources[/{name}]`
  (`listAttributeSources`, `putAttributeSource`, `deleteAttributeSource`;
  management.authz.read|publish; config events), POST
  `/authz/attribute-sources/{name}:test` (`testAttributeSource`,
  management.authz.read, none).
- **Tests:** HTTP source with `httptest` (egress test mode), PostgreSQL
  source against the test database (read-only enforced: an `UPDATE` in the
  query is rejected at publish and would fail at run time), TTL caching,
  error modes, SSRF blocked for private hosts outside tests.
  `// Covers: AUTHZ-19`.
- **Acceptance:** gates pass.

### T2.18 — Policy import and compatibility

- **Features:** AUTHZ-20. **Owner:** Backend. **Depends on:** T2.0a (T2.1,
  T2.4 for validation in tests). **Class:** L.
- **Files owned:** `internal/modules/authz/internal/importer/`,
  `internal/modules/authz/importer.go`,
  `internal/api/management/authz_import.go`, `fixtures_authz_import.go`.
- **Dependencies:** `github.com/open-policy-agent/opa` v1.23.0 (Apache-2.0,
  released 2026-11-26; only package `v1/ast`; v1.23.1–v1.23.3 are newer than
  two weeks and are re-evaluated by the monthly upgrade review).
- **Behaviors:** XACML 3.0 (XML, `encoding/xml` with a size limit of 5 MiB,
  no DTD processing): `PolicySet`/`Policy`/`Rule` with combining algorithms
  `deny-overrides`, `permit-overrides`, `first-applicable`,
  `deny-unless-permit`, `permit-unless-deny`; targets and conditions using
  the string, integer, boolean, date-time and IP functions translated into
  Cedar policies (and role or attribute conditions); unsupported functions,
  obligations and advice reported per element. Rego (OPA `v1/ast`): modules
  whose rules are boolean `allow`/`deny` over `input` with comparisons,
  `in`, set membership, `startswith`, `endswith`, `net.cidr_contains`,
  `time.now_ns` translated into Cedar; everything else reported. Output: a
  draft policy set plus a report (`translated`, `partially_translated`,
  `untranslatable` with reasons); never publishes.
- **Operations:** POST `/authz/imports:xacml` (`importXacml`), POST
  `/authz/imports:rego` (`importRego`); management.authz.write;
  `authz.policy_imported` (companion `config.draft_saved`).
- **Tests:** corpus of XACML 3.0 conformance-style policies and Rego
  examples with expected Cedar output (golden), decision equivalence on
  generated requests for translated policies, malicious XML (billion
  laughs, external entity) rejected, fuzz both parsers. `// Covers:
  AUTHZ-20`.
- **Acceptance:** gates pass.

### T2.19 — UI and feature authorization

- **Features:** AUTHZ-23. **Owner:** Frontend + Backend. **Depends on:**
  T2.7, T2.13, T1.6a. **Class:** L.
- **Files owned:** `internal/modules/authz/internal/snapshot/`,
  `internal/modules/authz/snapshot.go`, `internal/api/authzapi/permissions.go`,
  `fixtures_authz_permissions.go`, `sdk/js/packages/react/` (React helpers),
  `sdk/js/packages/authz/src/permissions/`.
- **Behaviors:** `GET /v1/authz/permissions?modules=ui&app=<client_id>`
  with the user's access token returns the snapshot `{permissions: [keys],
  version, token, expires_in}` limited to the requested modules (default
  `ui`) for this application and user (organization from the token when B3
  adds it); delivery recorded (`authz.snapshot_delivered` (S)); the SSE
  change stream of T2.13 (per subject) tells clients to refetch within 30 s.
  TypeScript: `createPermissionClient({baseUrl, getToken})` with cache and
  refresh on change events; React (19.3.1 per plan baseline, peer
  dependency): `<PermissionsProvider>`, `usePermissions()` returning
  `can(key)`, `<Can permission="…">` with optional `fallback`; wildcard
  evaluation client-side only over keys the server returned (no wildcard
  expansion of unknown keys).
- **Operations:** GET `/v1/authz/permissions` (`getPermissionSnapshot`,
  authz.permissions.read, `authz.snapshot_delivered`).
- **Tests:** snapshot content and module filter, change → refetch within
  30 s (fake timers), React helpers with Testing Library (16.3.3, plan
  baseline), `<Can>` renders and hides. `// Covers: AUTHZ-23`.
- **Acceptance:** gates pass; `make sdk-js-test` passes.

### T2.20 — API endpoint authorization middleware

- **Features:** AUTHZ-25. **Owner:** SDK. **Depends on:** T2.5, T2.14,
  T1.6d. **Class:** L for Go, Node.js, Java and Python; **T** for .NET (no
  .NET toolchain here; deviation D4).
- **Files owned:** `sdk/go/authz/middleware/`, `sdk/js/packages/authz/src/middleware/`,
  `sdk/java/authz/` (Maven module), `sdk/python/portun_authz/`, Makefile
  targets `sdk-go-test`, `sdk-js-test`, `sdk-java-test`, `sdk-python-test`.
- **Common behavior (all languages):** configuration `{issuer, audience,
  pdp: central URL | sidecar socket | embedded (Go), routes: [{method,
  path pattern, permission, resource?: {type, id from path param}}],
  report: true}`; verify the bearer JWT locally (JWKS cached 300 s,
  `alg` allow-list `ES256 RS256 PS256 EdDSA`, `iss`, `aud`, `exp`, `nbf`,
  `typ at+jwt`); coarse checks from token claims when the route's
  permission is a module-level catalog key present in `permissions`;
  otherwise an AuthZEN evaluation with the subject from `sub`, the resource
  from the path; deny → 403 RFC 9457 problem (`permission_denied`),
  missing or invalid token → 401 with `WWW-Authenticate`; every decision
  reported (T2.14 reporter); route mappings can be loaded from an OpenAPI
  document's `x-permission` extensions.
- **Per language:** Go (`net/http` middleware `Require(permission)` and
  `RequireOn(permission, resource)`, module `github.com/antonyrejith/portun/sdk/go`
  as a separate Go module in `sdk/go` with its own `go.mod`, depending only
  on go-jose v4.1.9); Node.js (TypeScript, a framework-agnostic `(req, res,
  next)` middleware usable by Express and Fastify's `onRequest` hook, plus a
  NestJS guard adapter; zero runtime dependencies: JWS verification through
  WebCrypto `crypto.subtle`);
  Java (Jakarta Servlet `Filter`, Java 21, Maven 3.9.11, dependencies
  `jakarta.servlet:jakarta.servlet-api` 6.1.0 (provided),
  `com.fasterxml.jackson.core:jackson-databind` 2.23.0 (Apache-2.0); tests
  JUnit 6.1.3 — see L1); Python (3.13; ASGI middleware for
  Starlette/FastAPI and WSGI middleware for Flask/Django; one runtime
  dependency, `cryptography` 50.0.2 (Apache-2.0 OR BSD-3-Clause; the
  standard library cannot verify ECDSA or RSA signatures; 51.0.x is newer
  than two weeks), tests pytest 9.2.0 (MIT)).
- **Tests:** each language: a table of routes, tokens (valid, expired,
  wrong audience, wrong `alg`, `none`), PDP allow/deny via a stub PDP, report
  sent; a cross-language conformance runner (`sdk/conformance/`) feeds the
  same JSON test cases to every implementation. `// Covers: AUTHZ-25`.
- **Acceptance:** `make sdk-go-test sdk-js-test sdk-java-test sdk-python-test`
  pass; .NET recorded as class T.

### T2.21 — Admin roles

- **Features:** AUTHZ-27. **Owner:** Security. **Depends on:** T2.5, T2.7,
  T1.8a. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authz/internal/adminroles/`,
  `internal/modules/authz/adminroles.go`, `internal/api/apimw/engine_authorizer.go`,
  `internal/api/management/admin_roles.go`, `fixtures_admin_roles.go`,
  `internal/api/apitest/` (admin-permission matrix per built-in role).
- **Behaviors:** the administration environment of every tenant (ADR-0030)
  gets a built-in authorization model and catalog for the Management API:
  catalog module `management` whose keys are the OpenAPI
  `x-required-permission` values (generated from the embedded documents),
  built-in roles Owner (everything), Admin (everything except
  `management.admin_roles.write` and key revocation), Developer
  (applications, APIs, flows, templates, config read and write; no users'
  personal data reveal), Security admin (signing keys, policies, sessions,
  credentials, audit), Support (users read, sessions revoke, credentials
  read; no reveal without step-up), Auditor (every `*.read` and audit
  search/export/verify), Billing (B10 billing resources; in B2 only the
  role exists with no permissions); custom admin roles scoped to an
  environment (`role:<env id>/<key>`) or, from B3, an organization;
  `apimw.EngineAuthorizer` replaces `ScopeAuthorizer`: an operation is
  allowed when the admin holds the permission for the path's environment
  (decision recorded like any other); service clients keep scope checks
  intersected with their role assignments; the console's sign-in gets the
  role summary in the token through T2.15.
- **Operations:** GET `/v1/admin-roles` (`listAdminRoles`), PUT
  `/v1/admin-roles/{role_key}` (`putAdminRole`), GET/POST
  `/v1/admins/{user_id}/role-assignments`, DELETE
  `/v1/admins/{user_id}/role-assignments/{assignment_id}`
  (`listAdminRoleAssignments`, `assignAdminRole`, `unassignAdminRole`;
  `management.admin_roles.read|write`; `config.bundle_published`,
  `authz.admin_role_assigned|unassigned`).
- **Tests:** the admin-permission matrix of plan 09 §4 (every Management
  operation × every built-in role, expected allow/deny table generated from
  the role definitions and compared with actual responses), custom role
  scoped to one environment denied on another, owner cannot be removed if
  last owner (`conflict`). `// Covers: AUTHZ-27`.
- **Acceptance:** gates pass; B1's scope authorizer is no longer used for
  administrators.

### T2.22 — Component import and drift detection

- **Features:** AUTHZ-30. **Owner:** Backend. **Depends on:** T2.0a (T2.7 for
  catalog types in tests). **Class:** L.
- **Files owned:** `internal/modules/authz/internal/drift/`,
  `internal/modules/authz/drift.go`, `internal/api/management/authz_components.go`,
  `fixtures_authz_components.go`, `sdk/go/authz/report/keys.go` and
  `sdk/js/packages/authz/src/report/keys.ts` (key usage reporting).
- **Behaviors:** import API components from an OpenAPI 3.x document (one
  component per tag or path group, actions from methods or `x-permission`),
  MCP components from a `tools/list` JSON response (one component per
  server, action `invoke` per tool), UI components from a manifest
  (`{routes: [{path, name}], features: [{key, name}]}`); every import
  produces a draft catalog and a diff (added, removed, unchanged) against
  the published catalog; never publishes. Drift: SDKs report permission
  keys used in code (`POST /v1/authz/decisions:report` field `keys_used`
  or `POST /v1/authz/reported-keys`), stored in `authz.reported_keys`
  (deduplicated per key and source, at most one write per hour per key,
  audited `authz.reported_key_recorded`); `GET /authz/drift` lists keys
  used but missing from the catalog and catalog keys never used in 30 days.
- **Operations:** POST `/authz/components:import` (`importComponents`,
  management.authz.write, `authz.components_imported` with companion
  `config.draft_saved`), GET `/authz/drift` (`getAuthzDrift`,
  management.authz.read, none), POST `/v1/authz/reported-keys`
  (`reportKeys`, authz.decisions.report, `authz.reported_key_recorded`).
- **Tests:** imports from the B0/B1 Portun OpenAPI documents themselves,
  an MCP tools fixture and a UI manifest; diff correctness; drift listing.
  `// Covers: AUTHZ-30`.
- **Acceptance:** gates pass.

## 6. Integration and review

### T2.23 — Wiring, AuthZEN interoperability, benchmarks and matrices

- **Owner:** Backend + Test. **Depends on:** every B2 task and B1 T1.10a.
- **Work:** wire the `authz` module, workers (purge, group sync, role
  reconciler, rollout monitor, simulations) and routes (`/access/v1/*`,
  `/.well-known/authzen-configuration`, `/v1/authz/*`) into
  `internal/app/portun`; remove pending fixtures and unimplemented
  embeddings for B2; add the Authorization API to the apitest matrices
  (isolation: another environment's client → 401, another tenant's
  objects never visible); AuthZEN interoperability: run the published
  AuthZEN interop test cases (the "todo" scenario of the AuthZEN working
  group: users, records, roles) against `/access/v1`, recorded as an E2E
  test; benchmarks: check p99 central with warm cache < 10 ms, edge
  embedded < 1 ms, decision logging overhead; Playwright journey for
  UI permission snapshots in a sample app.
- **Acceptance:** gates pass; interop cases green; benchmark baselines
  committed.

### T2.24 — Reviews, security reviews and corrections

- As B1 T1.11, for every B2 task; security reviews of `engine`,
  `guardrail`, `store`, `decisionlog`, `adminroles`, `pip`, the sync
  protocol and every SDK middleware.

## 7. Items that need the owner

| ID | Item | Where | Default if not answered |
|----|------|-------|-------------------------|
| D3 | **Deviation — owner approval required:** SDK code (Go, TypeScript, Java, Python helpers and middleware) is developed in this repository under `sdk/`, not in separate repositories per published SDK (D-09). Reason: B2 features AUTHZ-16, 23, 25, 32 and 30 need SDK code now, and separate repositories cannot be created from this environment; the release pipeline (B5/B11) publishes each `sdk/<lang>` directory to its own repository | T2.12, T2.14, T2.19, T2.20, T2.22 | Work proceeds under `sdk/`; moving the directories to their own repositories later is mechanical |
| D4 | **Deviation — owner approval required:** the .NET middleware of AUTHZ-25 cannot be built or tested here (no .NET toolchain); the requirement map classifies AUTHZ-25 as L | T2.20 | AUTHZ-25 is reported "L for four languages, .NET not verified (class T)" until a .NET environment is attached |
| L1 | Test-only JUnit (EPL-2.0) and the provided-scope Jakarta Servlet API (EPL-2.0 or GPL-2.0 with Classpath exception) are outside the permissive-license list; neither is shipped in Portun's binaries | T2.20 | Used for Java tests and compilation only; if declined, the Java middleware uses a JDK `HttpServer` filter and a self-written test runner |
| P1 | Formal Cedar policy analysis ("this change only narrows access", plan 04 §5.3) has no Go implementation; B2 provides what-if simulation instead | ADR-0029, T2.11 | Simulation only, analysis revisited when available |
| E1 | D-05 decided by desk spike for our own engine (a listed option); reversal gate in T2.3 | ADR-0005 | Own engine |

## Coverage table

Every B2 feature of the requirement map, with the one task that owns it.
Checked by script (report in the tracker).

| Feature | Task |
|---------|------|
| AUTHZ-01 | T2.1 |
| AUTHZ-02 | T2.7 |
| AUTHZ-03 | T2.3 |
| AUTHZ-04 | T2.3 |
| AUTHZ-05 | T2.4 |
| AUTHZ-06 | T2.5 |
| AUTHZ-07 | T2.6 |
| AUTHZ-08 | T2.5 |
| AUTHZ-09 | T2.11 |
| AUTHZ-10 | T2.2 |
| AUTHZ-11 | T2.12 |
| AUTHZ-12 | T2.13 |
| AUTHZ-14 | T2.14 |
| AUTHZ-16 | T2.12 |
| AUTHZ-17 | T2.15 |
| AUTHZ-18 | T2.16 |
| AUTHZ-19 | T2.17 |
| AUTHZ-20 | T2.18 |
| AUTHZ-21 | T2.8 |
| AUTHZ-22 | T2.9 |
| AUTHZ-23 | T2.19 |
| AUTHZ-25 | T2.20 |
| AUTHZ-26 | T2.10 |
| AUTHZ-27 | T2.21 |
| AUTHZ-28 | T2.8 |
| AUTHZ-29 | T2.7 |
| AUTHZ-30 | T2.22 |
| AUTHZ-32 | T2.14 |
| AUTHZ-33 | T2.13 |
