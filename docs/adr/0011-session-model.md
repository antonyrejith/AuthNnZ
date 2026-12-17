# ADR-0011: Session model: Valkey and PostgreSQL split, timeouts and logout

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([04 §7.1](../plan/04-architecture.md#71-stores), SESS-01, SESS-02, SESS-10, ADR-0026)

## Context
SSO sessions (SESS-01) need idle and absolute timeouts per tenant, app,
organization or risk level; users and admins list and revoke sessions and sign
out everywhere (SESS-02); SPAs need a backend-for-frontend token handler and
classic web apps server-side sessions (SESS-10). Session checks happen on every
authorize request (hot path); every durable write is audited (ADR-0008), so
"last seen" updates cannot go to PostgreSQL on every request.

## Options considered
1. PostgreSQL only: durable and simple, but a write per request for idle
   tracking, each with an audit record.
2. Valkey only: fast, but sessions vanish from listings and revocation on
   cache loss, and there is no audited record of a session's existence.
3. Split: PostgreSQL is the registry (existence, authentication facts,
   absolute expiry, revocation); Valkey holds the hot state (idle timer, last
   activity) and is authoritative for idleness. Chosen.

## Decision
- **Cookie:** `__Host-portun_sid` (Secure, HttpOnly, SameSite=Lax, Path=/),
  value an opaque random 256-bit token; the server stores only its SHA-256.
  There is one session cookie per environment host.
- **PostgreSQL `session.sessions`** (one row per session): ID (`ses_…`), user,
  token hash, created and authentication time, `acr`, `amr`, device ID,
  guest flag, absolute expiry, idle timeout in force, revocation time and
  reason, encrypted client IP and user agent (personal data under the user's
  data key, ADR-0032), version. Written on creation, on re-authentication or
  step-up (new `acr`/`amr`, `auth_time`), and on revocation; each write is an
  audited change (`session.created`, `session.elevated`, `session.revoked`).
  `session.session_clients` lists the applications that obtained tokens from
  the session (for RP logout and listings), written once per new client.
- **Valkey** (grouped by user, ADR-0026): `…:{session:<user>}:sess:<sid
  hash>` holds the sealed hot state (session ID, user, `acr`, `amr`,
  `auth_time`, last activity, idle deadline, absolute deadline) with TTL =
  min(idle deadline, absolute deadline); each validated use slides the idle
  deadline by rewriting the entry with the new deadline and TTL.
  `…:{session:<user>}:index` is a sorted set of the user's session hashes.
- **Validation:** a session is valid only when the Valkey entry exists, the
  absolute deadline has not passed, and the registry row is not revoked
  (row checked through a 30-second in-process cache invalidated by the
  `session.revoked` event). A missing Valkey entry is treated as idle-expired
  (fail closed): loss of Valkey signs users out, never in.
- **Timeouts:** the effective idle and absolute timeouts are the strictest of
  the environment settings `session.idle_timeout_seconds` (default 1,800) and
  `session.absolute_timeout_seconds` (default 43,200), the application's
  values in its `oauth.client` spec, and every matching `session.policy`
  configuration object (CEL condition over `app`, `org`, `risk`, `user`),
  computed when the session is created or elevated.
- **Revocation and sign-out everywhere:** revoking sets `revoked_at` in the
  registry (audited), deletes the Valkey entry, revokes the refresh-token
  families bound to the session (oauth module, through the
  `session.revoked` event consumed in the same process and durably on the
  bus), and emits `evt.session.ended`. "Sign out everywhere" does this for all
  of a user's sessions in one transaction.
- **RP-initiated logout** (OIDC RP-Initiated Logout 1.0) is served by the
  oauth module and calls the session facade. Front-channel and back-channel
  logout delivery belong to their own feature and consume `evt.session.ended`.
- **Guest sessions** (AUTH-23) are ordinary sessions of a user whose
  `is_guest` flag is set; upgrading the user keeps the session and records
  `session.elevated`.
- **BFF token handler (SESS-10)** is served at `/bff/v1/{client_id}/…` by the
  session module for clients of type `spa` with `bff.enabled`: it runs the
  authorization code flow with PKCE as a confidential client, keeps tokens
  server-side in Valkey sealed with the environment data key
  (`…:bff:<bff session hash>`, TTL = refresh-token lifetime), gives the
  browser only an `__Host-portun_bff` cookie (HttpOnly, Secure,
  SameSite=Strict), requires a CSRF header (`X-Portun-CSRF`) on unsafe
  methods, and proxies `/bff/v1/{client_id}/api/{upstream}/…` to upstream base
  URLs registered on the client, adding the access token and refreshing it
  when needed. The same handler serves classic server-rendered web apps in
  proxy mode. Upstream calls go through `platform/egress`.

## Consequences
- The hot path costs one Valkey read and write; PostgreSQL is written only when
  a session starts, changes assurance or ends.
- Listing and revocation survive cache loss; idleness does not, and fails
  closed.
- Idle-time precision is per request; absolute expiry is exact.
