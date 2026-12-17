# ADR-0028: Consistency tokens for authorization (zookies)

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (AUTHZ-10, AUTHZ-33, [04 §5.4](../plan/04-architecture.md#54-performance-and-consistency), ADR-0005)

## Context
Checks are cached centrally, in sidecars and in SDKs. A client that has just
written a relationship ("share document 42 with Bob") must be able to ask for
a decision at least as fresh as that write, without forcing full consistency
on every call (the "new enemy" problem of Zanzibar). Tokens must be opaque,
bound to the tenant and environment, and must work with replicas and edge PDPs.

## Options considered
1. A per-environment revision counter incremented in every write
   transaction: simple tokens, but every relationship write in an environment
   serializes on one row.
2. Commit timestamps: clock skew between nodes breaks ordering.
3. **PostgreSQL transaction IDs and snapshots** (as SpiceDB does on
   PostgreSQL): each tuple records `created_xid`/`deleted_xid`; a write's token
   carries its transaction ID; any snapshot in which that transaction is
   visible is fresh enough. No hot row, exact semantics. Chosen.

## Decision
- **Token content** (version 1): `xid` (the writing transaction's
  `pg_current_xact_id()`, or for reads the `xmin` of the snapshot used), tenant
  ID, environment ID. Encoded as `zk1_` + base64url( version ‖ xid (8 bytes) ‖
  HMAC-SHA256(K, version ‖ tenant ‖ environment ‖ xid)[:16] ), where `K` is
  derived with `envelope.DEK.MAC` from the environment key
  `authz/zookie/<environment TypeID>`. A token from another environment or a
  forged token fails with `invalid_request` (`consistency_token_invalid`).
- **Returned by** every relationship write and delete, every model or policy
  publication (the bundle publication transaction's xid), and every check
  (the snapshot used).
- **Requested consistency** (AuthZEN `context.consistency` or the
  `Consistency` header of the Portun API):
  - `minimize_latency` (default): any cached result or replica;
  - `at_least_as_fresh` with a token: the evaluation snapshot must see the
    token's xid (`pg_visible_in_snapshot(xid, pg_current_snapshot())`); a
    cached entry is usable only if its recorded snapshot watermark sees it; a
    replica that does not yet see it is bypassed for the primary;
  - `fully_consistent`: no cache, primary, current snapshot.
- **Watch and invalidation** (AUTHZ-33): the watch reads changes between two
  snapshots S1 and S2 — tuples whose `created_xid` or `deleted_xid` is visible
  in S2 and not in S1 — ordered by xid, and returns S2 as the next cursor
  token. The PDP, sidecars and SDK snapshot endpoints use it to invalidate
  caches; the `evt.authz.changed` bus event (tenant and environment in the
  payload) only wakes watchers.
- **Edge PDPs** apply watch batches in order and report their watermark; a
  request with a token newer than the edge watermark is forwarded to the
  central PDP (plan 04 §5.4).
- **Garbage collection** of soft-deleted tuples keeps them for the
  consistency window (24 hours default); a token older than the window is
  accepted but evaluated `fully_consistent`.

## Consequences
- Writes never contend on a revision row; tokens are cheap to compare.
- Tokens are meaningful only within one PostgreSQL cluster. Moving a tenant
  between cells (B10) invalidates outstanding tokens, which then degrade to
  `fully_consistent` (safe, slower).
