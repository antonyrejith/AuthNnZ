# ADR-0005: Authorization model language, engine (decision D-05) and relationship storage

- Status: proposed — decides D-05 by desk spike (evidence below); confirmed or reversed by the T2.3 benchmark gate
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (D-05, [04 §5](../plan/04-architecture.md#5-authorization-engine-design), [07 §2](../plan/07-access-coverage.md#2-authorization-coverage), [14](../plan/14-integration-and-enforcement.md))

## Context
One model must express RBAC, ReBAC and ABAC (AUTHZ-01–04) with CEL conditions
and Cedar guardrails (AUTHZ-05), answer checks in p99 < 10 ms centrally and
< 1 ms at the edge (AUTHZ-12), explain every decision (AUTHZ-08), support
consistency tokens (AUTHZ-10), search (AUTHZ-07) and data filtering
(AUTHZ-11), and — like every write in Portun — store every relationship
change through `audit.Change` under row-level security (ADR-0002, ADR-0008).
D-05 left the relationship engine to a spike: OpenFGA, SpiceDB or our own,
"behind our own model language and interface".

## Options considered (desk spike, 2026-12-17)
1. **OpenFGA v1.23.1 embedded** (Apache-2.0): proven Zanzibar semantics. Its
   module requires 151 modules (53 direct), including its own CEL module
   (`cel.dev/cel-go` v0.33.4) beside ours (`github.com/google/cel-go` v0.30.0)
   and MySQL/SQLite drivers. Its storage owns its own tables and writes them
   itself: tuple writes cannot run inside `audit.Change`, cannot use our RLS
   policies, and would be invisible to (or flagged by) the change-capture
   reconciler. Using it means either a second storage path that breaks the 100 %
   audit guarantees or implementing its storage interface on our tables, which
   leaves only its evaluator.
2. **SpiceDB v1.58.0 embedded** (Apache-2.0): 251 module requirements (119
   direct), a CEL fork (`github.com/authzed/cel-go` v0.32.0), designed as a
   server; the same storage and audit problems as option 1.
3. **Our own engine** on our tables, with OpenFGA's and SpiceDB's published
   semantics and test suites as references. The evaluator of a Zanzibar model
   (union, intersection, exclusion, tuple-to-userset, wildcards, conditions) is
   a few thousand lines; storage, audit, consistency and tenancy are ours
   anyway. Chosen: allowed by D-05, keeps one CEL implementation, one storage
   path and the audit guarantees.

## Decision

### Model language (AUTHZ-01)
Text DSL compatible in spirit with plan 04 §5.2, compiled to a JSON form that
is the stored and exchanged representation. Grammar (EBNF, whitespace and
`#` comments ignored):

```ebnf
model       = "model" "1.0" { type_def | condition_def } ;
type_def    = "type" ident [ "relations" { rel_def } ] [ "permissions" { perm_def } ] ;
rel_def     = "define" ident ":" rel_expr ;
perm_def    = "define" ident ":" perm_expr ;
rel_expr    = direct [ ( "or" | "and" | "but not" ) perm_expr ] ;
direct      = "[" subject_ref { "," subject_ref } "]" ;
subject_ref = ident [ "#" ident | ":*" ] [ "with" ident ] ;
perm_expr   = term { ( "or" | "and" | "but not" ) term } ;   (* "but not" binds weakest, left-assoc *)
term        = ident | ident "from" ident | "(" perm_expr ")" ;
condition_def = "condition" ident "(" param { "," param } ")" "{" cel_expr "}" ;
param       = ident ":" cel_type ;   (* bool, int, double, string, timestamp, duration, list<…>, map<string,…>, ipaddress *)
ident       = /[a-z][a-z0-9_]{0,63}/ ;
```

- Built-in types available to every model: `user` (identity users),
  `group` (with relation `member: [user, group#member]`, kept in sync with
  identity groups, AUTHZ-22), `service` (OAuth service clients), `role`,
  `permission` (catalog keys, AUTHZ-29) and `organization` (empty until B3).
- Limits: 200 types, 100 relations per type, expression depth 10, evaluation
  depth 25, fan-out 1,000 per step (configurable per tenant within platform
  ceilings).
- Compiler checks: unknown types and relations, `from` targets that are not
  relations of the referenced type, conditions that do not type-check in CEL,
  unreachable permissions, rewrite cycles without a base case.
- Stored as configuration kind `authz.model` (spec `{ "dsl": "…", "compiled":
  {…} }`, `compiled` set at validation), published in bundles; the model
  version is the bundle version.

### Relationship storage (AUTHZ-03)
Table `authz.tuples` (tenant- and environment-scoped, RLS):

| Column | Type | Note |
|--------|------|------|
| `tenant_id`, `environment_id` | uuid | RLS |
| `id` | uuid | UUIDv7, primary key with `tenant_id` |
| `object_type`, `object_id` | text | `document`, `doc_42` |
| `relation` | text | |
| `subject_type`, `subject_id` | text | `user`, `usr_…`; `*` for wildcards |
| `subject_relation` | text NOT NULL DEFAULT `''` | `member` for `group:eng#member` |
| `condition_name` | text NULL | |
| `condition_context` | jsonb NULL | bound parameters |
| `expires_at` | timestamptz NULL | time-bound tuples (delegation, JIT) |
| `created_xid` | xid8 NOT NULL DEFAULT `pg_current_xact_id()` | snapshot visibility, ADR-0028 |
| `deleted_xid` | xid8 NULL | soft delete |

Unique live tuple: `(tenant_id, environment_id, object_type, object_id,
relation, subject_type, subject_id, subject_relation) WHERE deleted_xid IS
NULL`. Indexes: forward `(tenant_id, environment_id, object_type, object_id,
relation)`, reverse `(tenant_id, environment_id, subject_type, subject_id,
subject_relation)`, watch `(tenant_id, environment_id, created_xid)` and
`(tenant_id, environment_id, deleted_xid)`. Writes go through `audit.Change`
(`authz.relationship_written`, `authz.relationship_deleted`; bulk writes one
record listing all rows); deletes set `deleted_xid`; a retention job removes
soft-deleted rows older than the consistency window (default 24 hours) with an
audited record.

### Evaluation (AUTHZ-03, AUTHZ-04, AUTHZ-08)
- `Check(object#permission@subject)` evaluates the compiled rewrite tree:
  direct tuples (with wildcard and userset expansion), `or` (any branch, run
  concurrently with a bounded worker budget, short-circuit), `and`, `but not`,
  `X from Y` (tuple-to-userset). Each branch records a trace node for
  explanations.
- Conditions: a tuple with `condition_name` contributes only when its CEL
  program (compiled once per model version, cost limit 100,000, timeout
  50 ms) evaluates true over the tuple's `condition_context` merged with the
  request `context`; a missing parameter makes the result `conditional`,
  reported to the caller with the missing names, and denies.
- Expired tuples (`expires_at <= now`) never contribute.
- Results are cached per process (LRU, per tenant budget) keyed by (tenant,
  environment, model version, object, permission, subject, snapshot
  watermark); invalidated by the relationship watch (ADR-0028).
- Decision = (relationship permit OR Cedar permit) AND no Cedar forbid
  (ADR-0029); explanation lists the path that granted access (or the closest
  failing branches) and the guardrails that matched.

## Consequences
- Every authorization change is audited, isolated by RLS and reconciled like
  any other write.
- We own the evaluator's correctness: T2.3 ports the published OpenFGA and
  SpiceDB semantics into table-driven tests and property tests, and fuzzes the
  DSL. **Reversal gate:** if T2.3 cannot meet p99 < 10 ms for a check at depth
  6 with 10 million tuples (warm cache) on the reference machine, the
  evaluator is replaced by OpenFGA's evaluator package on our storage, and this
  ADR is revised.
