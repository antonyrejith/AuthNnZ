# ADR-0026: Valkey client, key layout and tenant isolation in the cache

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([04 §7.1](../plan/04-architecture.md#71-stores), [08 §1.6](../plan/08-engineering-standards.md#16-version-baseline-verified-21-november-2026), ADR-0002)

## Context
From B1 on, hot ephemeral data lives in Valkey: flow transactions, SSO session
state, one-time codes and magic links, authorization codes, opaque access
tokens, revoked-token markers, rate-limit and brute-force counters, replay
caches, and (B2) authorization check caches. ADR-0002 requires every key to
start with the tenant and to be built only by helpers that take an
`ids.TenantID`. Valkey has no row-level security, so isolation rests entirely
on how keys are built. Loss of Valkey data must be tolerable (plan 04 §7.1)
and must fail closed.

## Options considered
1. **go-redis v9.24.1** (BSD-2-Clause): widely used, Redis-first.
2. **valkey-go v1.0.80** (Apache-2.0): the Valkey project's client,
   auto-pipelining, client-side caching, cluster and sentinel support, listed in
   the version baseline (plan 08 §1.6).
3. Our own RESP client: no dependency, but cluster, TLS and pipelining are
   substantial work.

## Decision
- **Client: `github.com/valkey-io/valkey-go` v1.0.80** (Apache-2.0, released
  2026-11-16; v1.0.81 of 2026-12-17 is too new to adopt). Only
  `internal/platform/valkey` imports it (depguard rule).
- **Server image:** `valkey/valkey:9.2.0@sha256:1c2b25b09f354c66fe994733acdf12fcfd4bdf6f3bd92b88a93a70378d884056`
  (plan baseline 9.2.0; digest read from Docker Hub on 2026-12-17). Tests use
  testcontainers module `github.com/testcontainers/testcontainers-go/modules/valkey`
  v0.45.0 (MIT) with that image.
- **Key layout.** Keys are values of the type `valkey.Key`, which only the
  package's builders can create:

  ```text
  t:<tenant TypeID>:<environment TypeID or "-">:<module>:<kind>:<part>…
  t:<tenant TypeID>:<environment TypeID or "-">:{<module>:<group>}:<kind>:<part>…   (grouped)
  p:<module>:<kind>:<part>…                                                     (platform)
  ```

  `module` and `kind` match `^[a-z][a-z0-9_]{0,31}$`; each part matches
  `^[A-Za-z0-9_-]{1,128}$` (hashes are base64url without padding). A grouped
  key puts a hash tag around module and group so that the keys of one group
  (for example one user's sessions) live in one cluster slot and can be
  changed together by a script. Keys are never built from raw user input: a
  value that a user supplies (a code, a token) appears in a key only as its
  HMAC or SHA-256 digest.
- **Typed operations only.** The package exposes `Get`, `Set` (with TTL,
  required), `SetNX`, `GetDel`, `Del`, `Expire`, `Incr` with TTL, set and sorted
  set operations, and `Run(script, keys…)` for scripts registered in the
  package (rate limiting, compare-and-delete, counters with lockout). There is
  no raw command API outside the package; a test fails if a script touches a
  key not passed in `KEYS`.
- **Values with personal data or secrets** (flow state, session claims, BFF
  tokens, OTP metadata) are sealed by the calling module with an environment
  data key from the key store (`keystore.SubjectKey(tenant,
  "valkey/<module>/<environment TypeID>")`), AES-256-GCM with the key as
  associated data, so a cache dump reveals nothing and a value cannot be moved
  to another key.
- **Every key has a TTL.** `Set` without a TTL does not exist.
- **Fail closed.** A missing key means "not found" (expired session, unknown
  code, no transaction). A Valkey outage makes the dependent operation fail
  with `errs.CodeUnavailable`; nothing falls back to "allowed". Rate limiters
  and brute-force counters fail closed for credential checks and fail open,
  with a metric and a log line, for read-only endpoints such as discovery and
  JWKS (static stability).
- **Connection and security:** `PORTUN_VALKEY_URL` (`secret.String`;
  `rediss://` with TLS in production), ACL user with the commands the package
  uses only, `PORTUN_VALKEY_*` settings for timeouts and pool size.
  Health: a readiness check pings Valkey.

## Consequences
- A key cannot be built without a tenant; a module cannot read another
  tenant's keys by mistake, and a lint rule forbids importing the client
  elsewhere.
- Losing Valkey logs users out and cancels logins in progress, which is
  acceptable for ephemeral data and never grants access.
- Per-tenant memory use can be reported by scanning the `t:<tenant>:` prefix
  (operations task in B10).
