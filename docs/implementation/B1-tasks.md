# B1 — Detailed Task Briefs: Identity, Core Authentication and OpenID Provider

**Status: proposed by the Principal Architect, 17 December 2026.** Refines
[00 §4.2](00-implementation-plan.md#42-b1-tasks) (T1.1–T1.11) into tasks that
lower-model implementation agents can carry out in parallel without making
design decisions. Every one of the 37 B1 features of the
[requirement map](01-requirement-map.md#b1--identity-core-authentication-and-openid-provider)
is owned by exactly one task ([coverage table](#coverage-table)).

Binding background: [CLAUDE.md](../../CLAUDE.md), the ADRs listed below, and
the B0 contracts (`audit.Change`, `db.InTenantTx`/`ReadTenant`, `outbox`,
`idempotency`, `apimw`, `apitest`, `dbtest`, `audittest`, `tenancytest`,
`configtest`).

| ADR | Decision used by B1 |
|-----|---------------------|
| [0004](../adr/0004-flow-engine-and-server-driven-ui.md) | Flow graph format, node contract, transactions, screen descriptors |
| [0006](../adr/0006-signing-keys-and-rotation.md) | Signing key storage, rotation, JWKS |
| [0011](../adr/0011-session-model.md) | Sessions in PostgreSQL and Valkey, timeouts, logout, BFF |
| [0012](../adr/0012-credential-storage.md) | Argon2id, pepper, TOTP, recovery codes, OTP, breached passwords |
| [0019](../adr/0019-front-end-workspace-and-hosted-login.md) | Front-end workspace, Lit renderer, Playwright |
| [0025](../adr/0025-token-formats-and-jose.md) | Token formats, go-jose wrapper, client assertions |
| [0026](../adr/0026-valkey-client-and-key-layout.md) | Valkey client, key layout, sealing, fail-closed rules |
| [0027](../adr/0027-webauthn-and-passkeys.md) | go-webauthn, passkey policy, MDS3 |
| [0030](../adr/0030-administrator-identities.md) | Administration environment, token authentication of the APIs |
| [0031](../adr/0031-module-map-b1-b2-and-contract-first-delivery.md) | Module map, contract-first rules |
| [0032](../adr/0032-personal-data-in-the-identity-store.md) | Encrypted personal data, blind indexes, masked reads |

## 1. Rules for every B1 task

1. **Files.** A task changes only the files and directories it owns (each
   brief's "Files owned"). Contract files (wave 0) change only through a
   correction to the contract task (ADR-0031 rule 2). New files inside an owned
   directory are allowed.
2. **Layers** (ADR-0016): facade `internal/modules/<m>/*.go`;
   `internal/<pkg>/` for domain, app and adapters. `domain` imports only the
   standard library, `platform/ids`, `platform/errs`. The layercheck and
   depguard rules apply unchanged.
3. **Writes** only through `audit.Change`/`ApplyTx`-style `*audit.Tx`
   functions, recording every row in `Record.Rows`; reads through
   `db.ReadTenant`. Events outside a transaction through `Auditor.Emit`
   (spool, strict). Every event type used is the constant registered by the
   contract task (§3.5); a new type needs a contract correction.
4. **Domain events** for other modules go to the outbox in the same
   transaction: `outbox.Insert(ctx, tx, outbox.Message{Stream: bus.StreamEvents,
   Subject: "evt.<module>.<type>", …})` with the tenant ID set.
5. **Errors:** `errs` codes only; problem details at the API edge; protocol
   endpoints use their standard's error format. Never echo secrets or
   personal data in errors.
6. **Logs:** `log/slog`, `snake_case` keys, `tenant_id` and `trace_id` from
   context; never passwords, codes, tokens, secrets, cookies or full personal
   data (use `secret.String`/`secret.Bytes`).
7. **Time:** every component takes a `Clock func() time.Time`; time-dependent
   tests use `testing/synctest` or the injected clock.
8. **Concurrency:** every goroutine has an owner and a stop path; workers are
   `Run(ctx) error` functions started by the wiring task.
9. **Tests:** table-driven, `t.Parallel()`, `-race`; integration tests behind
   `//go:build integration` with real PostgreSQL 19 (`dbtest`), Valkey 9.2.0
   (`valkeytest`, T1.0d) and embedded NATS; every test's doc comment names its
   features, `// Covers: AUTH-01, SEC-01`. Every integration suite ends with
   `audittest.AssertAllAudited` (no unaudited row). Every new tenant-owned table
   is checked by `dbtest.AssertRLS`. Every new parser or decoder gets a fuzz
   target with a seed corpus in `testdata/fuzz/`.
10. **API operations:** every operation in a task's table gets a real
    `apitest` fixture in the task's fixture file (replacing the pending one
    written by T1.0c); the permission, isolation and audit-coverage matrices
    must pass for it.
11. **Coverage:** ≥ 80 % per package, ≥ 90 % for security-critical packages
    (marked "strict" in briefs; the task adds them to `COVER_STRICT` in its
    own Makefile line, see T1.0a).
12. **Dependencies:** only those named in the brief, at the exact version
    given; the task that first imports a module adds it to `go.mod`
    (ADR-0031 rule 5).
13. **Gates before handing back:** `make pincheck lint build test
    test-integration tidy-check secrets cover-check generate-check` (and
    `web-lint web-test web-check` for front-end tasks), all passing, with the
    command output in the hand-back report. The tracker row is updated with
    the evidence.
14. **Hand-back report:** files changed, tests added (with `Covers:`),
    gate output, coverage per package, deviations from the brief (there should
    be none; ask instead).

**Verification classes** (requirement map): **L** automated here; **E**
against a local emulator or container; **X** needs external access (contract
tests here, live verification pending); **T** needs an unavailable toolchain.

## 2. Task index

| Task | Title | Features | Owner role | Depends on | Wave | Class |
|------|-------|----------|-----------|-----------|------|-------|
| T1.0a | Shared contracts: identifier kinds, audit event types, config and envelope extensions, fixture files, Makefile | — | Principal Architect + Backend | B0 | 0 | L |
| T1.0b | Database schemas and migrations of every B1 module | — | Database | B0 | 0 | L |
| T1.0c | API contracts: Management, Authentication and Account OpenAPI documents, generated servers, handler ports, JSON Schemas | — | Backend | B0 | 0 | L |
| T1.0d | `platform/valkey` client, key builders, sealing, `valkeytest`, Compose service | — | Backend | B0 | 0 | L |
| T1.0e | `platform/egress` SSRF-safe outbound HTTP client | — | Security | B0 | 0 | L |
| T1.0f | Audit spool group commit for high-rate authentication events | — | Backend | B0 | 0 | L |
| T1.1a | Identity: users, dynamic schema, identifiers, lifecycle, search | IDM-01, IDM-02, IDM-05, IDM-12 | Backend + Database | T1.0a–d | 1 | L |
| T1.1b | Identity: groups (static and dynamic) and device registry | IDM-03, IDM-14 | Backend | T1.0a–d | 1 | L |
| T1.2a | Passwords and breached-password detection | AUTH-01, AUTH-02 | Security | T1.0a–e | 1 | L, X |
| T1.2b | TOTP, HOTP, recovery codes, credential listing | AUTH-06 | Security | T1.0a–d | 1 | L |
| T1.2c | Email OTP and magic links | AUTH-03 | Security + Backend | T1.0a–d | 1 | E |
| T1.2d | Passkeys / WebAuthn | AUTH-05 | Security | T1.0a–d | 1 | L |
| T1.2e | Messaging: template engine, localization, email dispatch | DYN-10 | Backend | T1.0a–d | 1 | L |
| T1.3 | Signing keys, rotation, JWKS | SESS-04 | Security | T1.0a–c | 1 | L |
| T1.4a | SSO sessions, timeouts, listing, revocation, sign-out everywhere | SESS-01, SESS-02 | Backend | T1.0a–d | 1 | L |
| T1.4b | BFF token handler | SESS-10 | Backend + Security | T1.0a–e | 1 | L |
| T1.5a | Flow engine core | DYN-02 | Backend + Architect | T1.0a–d | 1 | L |
| T1.5b | Built-in nodes and default login and sign-up flows | — | Backend | T1.5a | 2 | L |
| T1.5c | MFA policies, step-up, remember device | AUTH-17, AUTH-19, AUTH-20 | Backend + Security | T1.5b | 3 | L |
| T1.5d | Recovery journeys and guest sessions | AUTH-08, AUTH-23 | Backend | T1.5b | 3 | L |
| T1.6a | OAuth/OIDC core: clients, authorize, code exchange, ID token, discovery | FED-01, OAUTH-01, OAUTH-05 | Backend + Security | T1.0a–e | 1 | L |
| T1.6b | Client authentication, client credentials, service accounts | OAUTH-02, M2M-01 | Security | T1.6a | 2 | L |
| T1.6c | Refresh tokens: rotation, reuse detection, lifetimes | OAUTH-03 | Security | T1.6a | 2 | L |
| T1.6d | Token formats, userinfo, introspection, revocation | OAUTH-06 | Security | T1.6a | 2 | L |
| T1.6e | Consent and RP-initiated logout | OAUTH-07 | Backend | T1.6a | 2 | L |
| T1.6f | API registry and resource indicators | OAUTH-04 | Backend | T1.6a | 2 | L |
| T1.6g | Native apps and app attestation | OAUTH-18 | Security | T1.6a | 2 | L |
| T1.7a | Headless Authentication API | UX-03 | Backend | T1.5a | 2 | L |
| T1.7b | Hosted-login renderer (Lit) | DYN-04 | Frontend | T1.0c | 1 | L |
| T1.8a | Administrator sign-in and token authentication of the APIs | — | Backend + Security | T1.0a–c | 1 | L |
| T1.9a | Brute-force and stuffing protection, security notifications | SEC-01, SEC-06 | Security | T1.0a–d | 1 | L |
| T1.9b | Rate limiting | SEC-02 | Backend | T1.0a, T1.0d | 1 | L |
| T1.10a | Wiring, composition and the login scenario | — | Backend + DevOps | waves 1–3 | 4 | L |
| T1.10b | End-to-end journeys, OpenID conformance, benchmarks | — | QA + Test | T1.10a | 5 | L |
| T1.10c | Matrices for the Authentication and Account APIs, protocol isolation tests, fuzz campaign | — | Test | T1.10a | 5 | L |
| T1.11 | Reviews, security reviews and corrections | — | Reviewers + all | T1.10b, T1.10c | 6 | — |

### 2.1 Parallel groups

Tasks in one group touch disjoint files and can run at the same time.

| Group | Tasks | Starts when |
|-------|-------|-------------|
| **G0 (contracts)** | T1.0a, T1.0b, T1.0c, T1.0d, T1.0e, T1.0f | Now (B0 merged) |
| **G1 (modules)** | T1.1a, T1.1b, T1.2a, T1.2b, T1.2c, T1.2d, T1.2e, T1.3, T1.4a, T1.4b, T1.5a, T1.6a, T1.7b, T1.8a, T1.9a, T1.9b | All of G0 merged |
| **G2** | T1.5b, T1.6b, T1.6c, T1.6d, T1.6e, T1.6f, T1.6g, T1.7a | Its G1 parent merged (T1.5a for T1.5b and T1.7a, T1.6a for T1.6b–g) |
| **G3** | T1.5c, T1.5d | T1.5b merged |
| **G4** | T1.10a | G1–G3 merged |
| **G5** | T1.10b, T1.10c | T1.10a merged |
| **G6** | T1.11 | G5 merged (reviews of earlier groups start as each task merges) |

Up to 16 agents work in G1. Within a group, tasks that consume another
task's facade code against their own port and a fake (ADR-0031 rule 3); the
real provider is connected in T1.10a.

### 2.2 Critical path

`T1.0a/T1.0c (contracts) → T1.5a (engine) → T1.5b (nodes, default flows) →
T1.5c (MFA, step-up) → T1.10a (wiring) → T1.10b (end-to-end, conformance) →
T1.11 (reviews)` — seven steps. The OAuth chain `T1.0c → T1.6a → T1.6b–g →
T1.10a` is one step shorter. Keeping T1.5a and T1.5b small and starting them
first shortens the increment.

## 3. Shared contracts (written in wave 0)

### 3.1 Identifier kinds (T1.0a, `internal/platform/ids/kinds.go`)

| Kind | Prefix | Go alias | Used by |
|------|--------|----------|---------|
| `IdentifierKind` | `idn` | `IdentifierID` | identity identifiers |
| `GroupKind` | `grp` | `GroupID` | identity groups |
| `DeviceKind` | `dev` | `DeviceID` | identity devices |
| `SegmentKind` | `seg` | `SegmentID` | saved user segments |
| `CredentialKind` | `crd` | `CredentialID` | authn credentials |
| `ChallengeKind` | `chl` | `ChallengeID` | email OTP and magic-link challenges |
| `RememberedDeviceKind` | `rmd` | `RememberedDeviceID` | remember device |
| `SessionKind` | `ses` | `SessionID` | SSO sessions |
| `TransactionKind` | `txn` | `TransactionID` | flow transactions |
| `AuthorizationRequestKind` | `azr` | `AuthorizationRequestID` | pending authorization requests |
| `GrantKind` | `gnt` | `GrantID` | consents |
| `RefreshFamilyKind` | `rfm` | `RefreshFamilyID` | refresh-token families |
| `RefreshTokenKind` | `rft` | `RefreshTokenID` | refresh tokens |
| `ClientSecretKind` | `sec` | `ClientSecretID` | client secrets |
| `AttestedKeyKind` | `atk` | `AttestedKeyID` | App Attest keys |
| `RelationshipKind` | `rel` | `RelationshipID` | B2 tuples |
| `DecisionKind` | `dec` | `DecisionID` | B2 decision records |
| `DelegationKind` | `dlg` | `DelegationID` | B2 delegations |
| `EdgeNodeKind` | `edg` | `EdgeNodeID` | B2 registered edge PDPs |

Applications keep `app_` (client IDs), signing keys keep `key_`, configuration
objects (flows, API resources, templates, policies) keep `cfg_`.

### 3.2 Configuration kinds (registered by the owning task with `RegisterConfig`)

| Kind | Owner | Spec (summary) | Semantic validator |
|------|-------|----------------|--------------------|
| `identity.user_schema` | T1.1a | `attributes: {name: {type, format?, pii, unique, searchable, required, enum?, max_length?, audiences: {read: [admin, self, app], write: [admin, self]}}}`, `lifecycle: {transitions: {"<from>-><to>": {guard?: CEL}}}` (CEL vars `user`, `actor`, `request`) | names `^[a-z][a-z0-9_]{0,63}$`, no clash with reserved names (`id`, `status`, `identifiers`, …); a published `unique` cannot be removed while values exist |
| `messaging.template` | T1.2e | `channel: email|sms`, `locales: {<BCP 47>: {subject?, html?, text}}`, `variables: [names]` | templates parse, only declared variables used, every locale has `text` |
| `messaging.text` | T1.2e | `locales: {<BCP 47>: {<key>: <ICU message>}}` | messages parse as ICU MessageFormat subset |
| `session.policy` | T1.4a | `condition: CEL` (vars `app`, `org`, `risk`, `user`), `idle_timeout_seconds`, `absolute_timeout_seconds` | at least one timeout |
| `flow` | T1.5a | ADR-0004 | ADR-0004 |
| `flow.mfa_policy` | T1.5c | `condition: CEL` (vars `app`, `org`, `risk`, `user`, `request`), `required: bool`, `allowed_factors: [webauthn, totp, hotp, email_otp, recovery_code]`, `phishing_resistant_only: bool`, `enrollment_grace_seconds`, `priority` | factors known; phishing-resistant-only allows only `webauthn` |
| `oauth.client` | T1.6a | §5 T1.6a | redirect URI rules, auth method fits type |
| `oauth.api_resource` | T1.6f | §5 T1.6f | identifier absolute URI, unique per environment |

### 3.3 Valkey key kinds (built with `valkey.TenantKey`/`GroupKey`, ADR-0026)

| Module | Kind | TTL | Content (sealed = AES-GCM with the environment data key) |
|--------|------|-----|------------------------------------------------------------|
| authn | `otp:<challenge>` | OTP TTL | sealed: user, email digest, HMAC of code, attempts, purpose, transaction, binding hash |
| authn | `ml:<sha256(token)>` | link TTL | sealed: challenge ID |
| authn | `breached:<prefix>` | 24 h | range response (online check) |
| session | `{session:<user>}:sess:<sha256(token)>` | idle/absolute | sealed hot session state |
| session | `{session:<user>}:index` | absolute max | sorted set of session hashes |
| session | `bff:<sha256(cookie)>` | refresh lifetime | sealed BFF tokens |
| flow | `txn:<txn id>` | transaction TTL | sealed transaction |
| oauth | `areq:<azr id>` | 900 s | sealed authorization request |
| oauth | `code:<sha256(code)>` | 60 s | sealed code record |
| oauth | `code_used:<sha256(code)>` | 600 s | family ID of tokens issued for the code |
| oauth | `at:<sha256(token)>` | token lifetime | sealed opaque access token claims |
| oauth | `jti_revoked:<jti>` | until `exp` | `1` |
| oauth | `assertion_jti:<client>:<jti>` | until `exp` | `1` (replay cache) |
| protect | `fail:user:<user>`, `fail:ip:<ip digest>`, `fail:asn:<asn>`, `fail:dev:<device>` | window | counters |
| ratelimit | `rl:<class>:<subject digest>` | period | GCRA state |

### 3.4 Permissions (OpenAPI `x-required-permission`)

`management.users.read|write|lifecycle|reveal`, `management.segments.read|write`,
`management.groups.read|write`, `management.devices.read|write`,
`management.credentials.read|write`, `management.sessions.read|write`,
`management.applications.read|write|secrets`, `management.apis.read|write`,
`management.grants.read|write`, `management.signing_keys.read|write`,
`management.templates.read`; Account API: `account.profile.read|write`,
`account.sessions.read|write`, `account.credentials.read|write`,
`account.grants.read|write`, `account.devices.read|write`; Authentication API:
`public` (no actor; see T1.0c).

### 3.5 Audit event types (T1.0a; category in brackets, (S) = through the spool)

| Module | Types |
|--------|-------|
| identity | `user.created`, `user.updated`, `user.deleted`, `user.status_changed`, `user.pii_revealed` [sensitive_read] (S), `user.searched` [sensitive_read] (S), `identifier.added`, `identifier.removed`, `identifier.verified`, `segment.created`, `segment.deleted`, `group.created`, `group.updated`, `group.deleted`, `group.member_added`, `group.member_removed`, `group.membership_recomputed`, `device.registered`, `device.updated`, `device.removed` — all [data] unless stated |
| authn | `credential.enrolled`, `credential.confirmed`, `credential.removed`, `credential.used`, `password.changed`, `password.reset`, `password.reset_by_admin`, `password.rehashed`, `recovery_codes.generated`, `recovery_code.redeemed`, `passkey.clone_suspected`, `remembered_device.created`, `remembered_device.removed` [authentication]; `otp.sent` (S), `magic_link.sent` (S), `otp.failed` (S) [authentication]; `mds.imported` [platform] |
| messaging | `message.sent` (S), `message.failed` (S) [data] |
| signing | `signing.key_created`, `signing.key_activated`, `signing.key_retired`, `signing.key_revoked` [key_management] |
| session | `session.created`, `session.elevated`, `session.client_added`, `session.revoked`, `session.revoked_all` [authentication]; `bff.login` (S), `bff.logout` (S) [authentication] |
| flow | `flow.transaction_started` (S), `flow.step_submitted` (S), `authentication.succeeded` (S), `authentication.failed` (S), `factor.succeeded` (S), `factor.failed` (S), `stepup.succeeded` (S), `stepup.failed` (S), `signup.completed` (S), `recovery.completed` (S), `recovery.link_issued_by_admin` (S), `guest.created` (S), `guest.upgraded` (S) [authentication] |
| oauth | `application.created`, `application.updated`, `application.deleted`, `client_secret.created`, `client_secret.revoked`, `api_resource.created`, `api_resource.updated`, `api_resource.deleted` [configuration]; `grant.created`, `grant.updated`, `grant.revoked`, `refresh_token.issued`, `refresh_token.rotated`, `refresh_family.revoked`, `app_attest_key.registered` [authentication]; `code.issued` (S), `token.issued` (S), `token.introspected` (S), `token.revoked` (S), `userinfo.read` (S), `client.authentication_failed` (S), `logout.completed` (S) [authentication] |
| protect | `protect.throttled` (S), `protect.locked_out` (S), `security.notification_sent` (S) [authentication] |
| apimw | `platform.break_glass_used` (S) [platform] |

Field classifications (registry `Fields`/`Details`): every identifier value,
email, phone, IP and user agent `personal`; every secret, token, code,
password hash, seed or private key `secret`.

## 4. Wave 0: contract tasks

### T1.0a — Shared contracts

- **Owner:** Principal Architect (review) + Backend. **Depends on:** B0. **Class:** L.
- **Files owned:** `internal/platform/ids/kinds.go` (+ its test), 
  `internal/platform/kms/envelope/` (new `MAC` method and tests),
  `internal/modules/config/` (facade, `internal/app`, `internal/domain`,
  `configtest`: the additions below only), `internal/modules/audit/` (only the
  new `EnsureSubjectKey` method, its file `subjectkey.go` and test),
  `internal/modules/{identity,authn,messaging,signing,session,flow,oauth,protect}/doc.go`,
  `…/events.go` and `…/contracts.go` (one each per module),
  `internal/modules/authn/settings.go` and the four settings stub files,
  `Makefile` (only `COVER_EXCLUDE` and `COVER_STRICT` lines), `.golangci.yml`
  (depguard rules listed below).
- **Work:**
  1. Add the identifier kinds of §3.1 to `kinds.go` and `AllKinds()`; the
     prefix-uniqueness test covers them.
  2. `envelope.DEK.MAC(info string, message []byte) ([]byte, error)`:
     HMAC-SHA256 under `crypto.DeriveKey(dek, nil, "portun.envelope.mac.v1/"+info, 32)`;
     `info` must be non-empty and ≤ 128 bytes. Strict coverage (security).
  3. `audit.(*Auditor).EnsureSubjectKey(ctx context.Context, subject string) (envelope.DEK, ids.KeyID, error)`:
     returns the context tenant's subject key from the key store cache or
     database; if none exists, creates it inside `a.Change` with one record
     of `TypeDataKeyCreated` listing the key rows (so first use outside a
     business transaction stays audited). Concurrent first calls must not
     create two keys (the key store's conflict handling, then re-read).
  4. Config module additions (facade signatures exactly):
     ```go
     // domain.Kind gains:
     Validate func(spec json.RawMessage) []ValidationIssue // semantic checks after the JSON Schema; nil = none
     // domain:
     type ValidationIssue struct{ Pointer, Code, Message string }
     // facade (config.Module):
     func (m *Module) Apply(ctx context.Context, kind, name string, spec json.RawMessage, note string, expectedVersion int64) (Object, Publication, error)
     func (m *Module) ApplyTx(ctx context.Context, tx *audit.Tx, kind, name string, spec json.RawMessage, note string, expectedVersion int64) (Object, Publication, error)
     func (m *Module) ArchiveTx(ctx context.Context, tx *audit.Tx, kind, name string, expectedVersion int64, note string) (Publication, error)
     func (m *Module) Archive(ctx context.Context, kind, name string, expectedVersion int64, note string) (Publication, error)
     func (m *Module) ObjectByName(ctx context.Context, kind, name string) (Object, Version, error)
     func (m *Module) BundleVersion(ctx context.Context, version int64) (*Bundle, error)
     type Derived[T any] struct{ /* LRU keyed by tenant, environment, checksum */ }
     func NewDerived[T any](size int, build func(*Bundle) (T, error)) *Derived[T]
     func (d *Derived[T]) Get(b *Bundle) (T, error)
     ```
     - `Apply`/`ApplyTx` create the object (`expectedVersion` 0) or save a
       new draft of the existing object with that name (`expectedVersion`
       must equal the object's version, else `precondition_failed`), run
       schema, CEL and `Validate` checks (`validation_failed` with pointers),
       and publish only that object, all in one transaction, recording
       `config.draft_saved` and `config.bundle_published`.
     - `ArchiveTx` marks the object archived (new audit type
       `config.object_archived`, registered by `config.RegisterEvents`) and
       publishes a bundle without it.
     - `BundleVersion` returns a published bundle of the context's
       environment by version (cache, then `config.bundles`), `not_found` if
       absent; transactions pinned to a version use it (ADR-0004).
     - `Derived.Get` builds once per bundle checksum (singleflight), keeps
       `size` entries, and returns the cached value afterwards.
     - Unit tests for each; the config scenario suite gains cases for apply,
       archive, version-pinned load and validator rejection.
  5. One `events.go` per B1 module with the exported constants of §3.5 and
     `func RegisterEvents(r *audit.Registry) error` registering each type with
     its category, the OCSF class that `audit/internal/ocsf.Map` assigns to
     that category (3004 entity management for `configuration`, `data`,
     `key_management`, `platform`; 3002 authentication for
     `authentication`; 6003 API activity for `sensitive_read`), and its
     `Fields` and `Details` classifications. Unit test per module: every
     constant is registered exactly once and the classifications cover every
     personal or secret field named in §3.5. Cross-module uniqueness is
     checked when T1.10a registers all modules in one registry.
  6. `Makefile`: add to `COVER_EXCLUDE` the test kits
     `internal/platform/valkey/valkeytest`, `internal/modules/identity/identitytest`,
     `internal/modules/authn/authntest`, `internal/modules/signing/signingtest`,
     `internal/modules/session/sessiontest`, `internal/modules/flow/flowtest`,
     `internal/modules/oauth/oauthtest`, `internal/modules/messaging/messagingtest`,
     `internal/modules/protect/protecttest`, `internal/api/authgen`,
     `internal/api/accountgen`; add to `COVER_STRICT`:
     `internal/platform/kms/envelope`, `internal/platform/valkey`,
     `internal/platform/egress`, `internal/modules/authn`,
     `internal/modules/signing`, `internal/modules/session`,
     `internal/modules/oauth`, `internal/modules/protect`.
  7. **Cross-module types.** Create `internal/modules/<m>/contracts.go` in
     each facade package below with exactly these exported types (fields as
     written in the owning task's facade block of this document), so that
     consumers compile against them while the provider is still being built;
     provider tasks use these types and never redefine them:
     - `identity`: `Status` and its constants, `IdentifierType` and its
       constants, `Identifier`, `IdentifierInput`, `User`, `CreateUserInput`,
       `Device`, `ObserveInput`;
     - `authn`: `CredentialType` and constants, `Credential`, `VerifyResult`,
       `SetReason` and constants, `PolicyViolation`, `Enrollment`, `Purpose`
       and constants, `OTPInput`, `MagicLinkInput`, `Challenge`,
       `ChallengeResult`, `PasskeyUser`, `CeremonyState`, `PasskeyLogin`;
     - `messaging`: `Email`, `Rendered`;
     - `session`: `Session`, `SessionClient`, `CreateInput`;
     - `flow`: `Purpose` and constants, `Binding`, `StartInput`,
       `Completion`, `Step`, `Submission`, `Outcome`;
     - `oauth`: `BFFClientConfig`, `AccessToken`, `ScopeInfo`,
       `ConsentQuery`, `ConsentDecision`;
     - `protect`: `Attempt`, `Verdict`.
  8. `internal/modules/authn/settings.go`: `func RegisterConfig(r
     *config.Registry) error` registering the settings returned by
     `passwordSettings()`, `oathSettings()`, `otpSettings()` and
     `passkeySettings()`, each defined in its own file returning `nil`
     (`password_settings.go`, `oath_settings.go`, `otp_settings.go`,
     `passkey_settings.go`), owned afterwards by T1.2a, T1.2b, T1.2c and
     T1.2d. Each authn service declares its own dependency struct and
     repository code, so the four tasks never share a file.
  9. depguard (`.golangci.yml`): `github.com/valkey-io/valkey-go` only in
     `internal/platform/valkey/**`; `github.com/go-jose/go-jose/v4` only in
     `internal/modules/signing/**` and `internal/modules/oauth/internal/jose/**`;
     `github.com/go-webauthn/webauthn` only in
     `internal/modules/authn/internal/passkey/**`; `golang.org/x/crypto/argon2`
     only in `internal/modules/authn/internal/password/**`; `crypto/sha1`
     only in `internal/platform/crypto/**`; `net/smtp` only in
     `internal/modules/messaging/internal/smtp/**`; `net/http` client use
     (`http.DefaultClient`, `http.Get`, `http.Post`) forbidden outside
     `internal/platform/egress/**` (forbidigo).
- **Acceptance:** all gates pass; config, envelope and audit additions have
  tests that prove each behavior above, including a failing apply that
  leaves no draft, an archive that removes the object from the next bundle,
  and a pinned bundle load after a newer publication.

### T1.0b — Database schemas and migrations

- **Owner:** Database. **Depends on:** B0. **Class:** L.
- **Files owned:** `internal/modules/<m>/migrations.go` (`func Migrations()
  migrate.Set`, embedding `internal/adapters/postgres/migrations/*.sql`) and
  those migration directories for `identity`, `authn`, `signing`, `session`,
  `oauth`; one test file per module,
  `internal/modules/<m>/migrations_integration_test.go`.
- **Conventions** (ADR-0002, `migrate` package documentation): every table
  below is tenant- and environment-scoped unless marked *platform*; it has
  `tenant_id uuid NOT NULL` first in the primary key, `environment_id uuid NOT
  NULL`, RLS enabled and forced, one policy `tenant_isolation` with the
  environment clause in the canonical form, `GRANT USAGE ON SCHEMA` and the
  listed table privileges to `portun_app` and `portun_platform`, no
  `TRUNCATE`, `TRIGGER` or `REFERENCES` grants. Foreign keys include
  `tenant_id`. Timestamps are `timestamptz`. `version bigint NOT NULL DEFAULT
  1` where stated. All migrations are `00001_<module>.sql` with a `Down`.
- **Schema `identity`:**
  ```sql
  identity.users (tenant_id, environment_id, id uuid,
    status text NOT NULL CHECK (status IN ('staged','invited','active','locked','suspended','deprovisioned')),
    is_guest boolean NOT NULL DEFAULT false,
    profile jsonb NOT NULL DEFAULT '{}',          -- non-personal attributes
    pii bytea NULL, pii_key_id uuid NULL,          -- AES-GCM JSON of personal attributes (ADR-0032)
    schema_version bigint NOT NULL DEFAULT 0,      -- bundle version of the user schema last validated
    locale text NULL, locked_until timestamptz NULL, status_changed_at timestamptz NOT NULL,
    created_at, updated_at, version,
    PRIMARY KEY (tenant_id, id))
    INDEX (tenant_id, environment_id, created_at, id); INDEX (tenant_id, environment_id, status);
    GIN INDEX ON profile jsonb_path_ops;
    -- privileges: SELECT, INSERT, UPDATE, DELETE
  identity.identifiers (tenant_id, environment_id, id uuid, user_id uuid NOT NULL,
    type text NOT NULL CHECK (type IN ('email','phone','username','custom')),
    custom_type text NOT NULL DEFAULT '',
    blind_index bytea NOT NULL, domain_index bytea NULL,
    value_ciphertext bytea NOT NULL, key_id uuid NOT NULL,
    verified boolean NOT NULL DEFAULT false, verified_at timestamptz NULL,
    is_primary boolean NOT NULL DEFAULT false, created_at,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES identity.users ON DELETE CASCADE,
    UNIQUE (tenant_id, environment_id, type, custom_type, blind_index))
    INDEX (tenant_id, environment_id, domain_index) WHERE domain_index IS NOT NULL;
    INDEX (tenant_id, user_id);
  identity.unique_values (tenant_id, environment_id, attribute text, blind_index bytea, user_id uuid,
    PRIMARY KEY (tenant_id, environment_id, attribute, blind_index), FK user ON DELETE CASCADE)
  identity.segments (tenant_id, environment_id, id, name text NOT NULL, filter text NOT NULL,
    created_by text NOT NULL, created_at, version, PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, environment_id, name))
  identity.groups (tenant_id, environment_id, id, name text NOT NULL, description text NOT NULL DEFAULT '',
    type text NOT NULL CHECK (type IN ('static','dynamic')), rule text NULL,
    CHECK ((type = 'dynamic') = (rule IS NOT NULL)),
    created_at, updated_at, version, PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, name))
  identity.group_members (tenant_id, environment_id, group_id uuid, member_type text CHECK (member_type IN ('user','group')),
    member_id uuid, source text NOT NULL CHECK (source IN ('static','rule')), added_at,
    PRIMARY KEY (tenant_id, group_id, member_type, member_id), FK group ON DELETE CASCADE)
    INDEX (tenant_id, member_type, member_id);
  identity.devices (tenant_id, environment_id, id, user_id uuid NOT NULL, name text NOT NULL,
    platform text NOT NULL DEFAULT '', cookie_hash bytea NOT NULL,
    attributes jsonb NOT NULL DEFAULT '{}', posture jsonb NOT NULL DEFAULT '{}',
    trusted boolean NOT NULL DEFAULT false, trusted_until timestamptz NULL,
    status text NOT NULL CHECK (status IN ('active','removed')),
    last_ip_ciphertext bytea NULL, key_id uuid NULL,
    first_seen_at, last_seen_at, version, PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, environment_id, cookie_hash), FK user ON DELETE CASCADE)
  ```
- **Schema `authn`:**
  ```sql
  authn.credentials (tenant_id, environment_id, id, user_id uuid NOT NULL,
    type text NOT NULL CHECK (type IN ('password','totp','hotp','recovery_codes','webauthn')),
    status text NOT NULL CHECK (status IN ('pending','active','disabled','suspected_clone')),
    name text NOT NULL DEFAULT '', secret bytea NULL, key_id uuid NULL,
    public_data jsonb NOT NULL DEFAULT '{}',
    webauthn_credential_id bytea NULL,
    created_at, updated_at, last_used_at timestamptz NULL, version,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, environment_id, webauthn_credential_id))
    INDEX (tenant_id, user_id, type);
    UNIQUE INDEX one_password ON (tenant_id, user_id) WHERE type = 'password' AND status = 'active';
    UNIQUE INDEX one_recovery ON (tenant_id, user_id) WHERE type = 'recovery_codes' AND status = 'active';
  authn.password_history (tenant_id, environment_id, id, user_id, hash_ciphertext bytea, key_id uuid, created_at,
    PRIMARY KEY (tenant_id, id)) INDEX (tenant_id, user_id, created_at DESC);
  authn.webauthn_users (tenant_id, environment_id, user_id uuid, user_handle bytea NOT NULL,
    PRIMARY KEY (tenant_id, user_id), UNIQUE (tenant_id, environment_id, user_handle))
  authn.remembered_devices (tenant_id, environment_id, id, user_id, device_id uuid NOT NULL,
    token_hash bytea NOT NULL, expires_at timestamptz NOT NULL, created_at,
    PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, token_hash))
  authn.mds_snapshots (id uuid PRIMARY KEY, serial bigint NOT NULL UNIQUE, next_update date NOT NULL,
    payload bytea NOT NULL, imported_at, imported_by text NOT NULL)   -- platform table: no tenant, no RLS;
    -- portun_platform: SELECT, INSERT; portun_app: SELECT
  ```
  (users referenced across modules carry no foreign key: modules do not
  reference each other's tables, ADR-0001; deletion is driven by the
  `evt.identity.user_deleted` event, see T1.2a.)
- **Schema `signing`:** ADR-0006 table, `status` CHECK (`next`, `active`,
  `retiring`, `retired`, `revoked`), `mode` CHECK (`software`, `kms`),
  `alg` CHECK (`ES256`, `RS256`, `PS256`, `EdDSA`),
  `UNIQUE INDEX one_active ON (tenant_id, environment_id, alg) WHERE status = 'active'`.
- **Schema `session`:**
  ```sql
  session.sessions (tenant_id, environment_id, id, user_id uuid NOT NULL, token_hash bytea NOT NULL,
    acr text NOT NULL DEFAULT '', amr text[] NOT NULL DEFAULT '{}', auth_time timestamptz NOT NULL,
    device_id uuid NULL, is_guest boolean NOT NULL DEFAULT false,
    idle_timeout_seconds integer NOT NULL, absolute_expires_at timestamptz NOT NULL,
    ip_ciphertext bytea NULL, user_agent_ciphertext bytea NULL, key_id uuid NULL,
    created_at, revoked_at timestamptz NULL, revoked_reason text NULL, version,
    PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, token_hash))
    INDEX (tenant_id, user_id, created_at DESC) WHERE revoked_at IS NULL;
  session.session_clients (tenant_id, environment_id, session_id uuid, client_id text, first_at,
    PRIMARY KEY (tenant_id, session_id, client_id), FK session ON DELETE CASCADE)
  ```
- **Schema `oauth`:**
  ```sql
  oauth.client_secrets (tenant_id, environment_id, id, client_id text NOT NULL,
    secret_hash bytea NOT NULL, hint text NOT NULL,            -- last 4 characters
    created_at, expires_at timestamptz NULL, revoked_at timestamptz NULL, version,
    PRIMARY KEY (tenant_id, id)) INDEX (tenant_id, environment_id, client_id);
  oauth.grants (tenant_id, environment_id, id, user_id uuid NOT NULL, client_id text NOT NULL,
    scopes text[] NOT NULL, resources text[] NOT NULL DEFAULT '{}',
    created_at, updated_at, expires_at timestamptz NULL, revoked_at timestamptz NULL, version,
    PRIMARY KEY (tenant_id, id))
    UNIQUE INDEX one_live ON (tenant_id, environment_id, user_id, client_id) WHERE revoked_at IS NULL;
  oauth.refresh_families (tenant_id, environment_id, id, user_id uuid NULL, client_id text NOT NULL,
    session_id uuid NULL, offline boolean NOT NULL, created_at, absolute_expires_at timestamptz NOT NULL,
    revoked_at timestamptz NULL, revoked_reason text NULL CHECK (revoked_reason IN
      ('reuse_detected','session_revoked','user_revoked','admin_revoked','client_revoked','code_reuse','expired')),
    version, PRIMARY KEY (tenant_id, id))
    INDEX (tenant_id, session_id) WHERE revoked_at IS NULL; INDEX (tenant_id, user_id, client_id);
  oauth.refresh_tokens (tenant_id, environment_id, id, family_id uuid NOT NULL, token_hash bytea NOT NULL,
    scopes text[] NOT NULL, resources text[] NOT NULL DEFAULT '{}', acr text NOT NULL DEFAULT '',
    amr text[] NOT NULL DEFAULT '{}', auth_time timestamptz NULL,
    issued_at, expires_at timestamptz NOT NULL, rotated_at timestamptz NULL,
    PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, token_hash),
    FK (tenant_id, family_id) REFERENCES oauth.refresh_families ON DELETE CASCADE)
  oauth.app_attest_keys (tenant_id, environment_id, id, client_id text NOT NULL, key_id_hash bytea NOT NULL,
    public_key bytea NOT NULL, counter bigint NOT NULL, created_at, version,
    PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, environment_id, client_id, key_id_hash))
  ```
- **Tests** (one integration file per module): migrations apply to an empty
  database and to themselves twice (idempotent `Up`); `dbtest.AssertRLS` on
  each schema; a behavioral test per schema that a second tenant sees no
  rows; the platform table `authn.mds_snapshots` is excluded from AssertRLS
  by name and its grants are asserted.
- **Acceptance:** gates pass; schemas match this brief exactly (a reviewer
  diffs them); no table without RLS except `authn.mds_snapshots`.

### T1.0c — API contracts

- **Owner:** Backend. **Depends on:** B0. **Class:** L.
- **Files owned:** `api/openapi/management/openapi.yaml` (B1 additions),
  `api/openapi/auth/openapi.yaml`, `api/openapi/account/openapi.yaml`,
  `api/openapi/openapi.go` (embed the two new documents),
  `api/schemas/ui/screen.schema.json`, `api/schemas/flow/flow.schema.json`,
  `internal/api/mgmtgen` (regenerated), `internal/api/authgen`,
  `internal/api/accountgen` (new, with `generate.go`),
  `internal/api/management/handler.go` and `management.go` (Deps port fields
  and `UnimplementedHandler` embedding only), new
  `internal/api/auth/` and `internal/api/account/` packages (server
  construction, Deps with ports, `UnimplementedHandler` embedding, no
  operation logic), `internal/api/apimw` (the `public` permission),
  `internal/api/apitest/fixtures.go` (registry split and `Pending` field) and
  the new per-task fixture files listed in item 6, `Makefile` (`api-diff` lines for the new documents, with baselines
  `api/openapi/baseline/auth.yaml` and `account.yaml` equal to the new
  documents).
- **Work:**
  1. Write every operation of the tables in this document's task briefs
     (sections "Operations") into the three documents, with complete request
     and response schemas (the "Resources" lists give every field), `snake_case`,
     TypeID patterns (`^usr_[0-9a-hjkmnp-tv-z]{26}$` style, as B0 does),
     examples on every schema, RFC 9457 errors on every error response,
     `x-required-permission`, `x-audit-event`, `x-audit-reason` where stated,
     `ETag`/`If-Match` on versioned resources, cursor pagination parameters on
     lists, `Idempotency-Key` on POST creations. The Management document keeps
     its B0 operations unchanged (`make api-diff` passes against the B0
     baseline).
  2. `apimw`: `func StepUpRequired(requiredACR string, maxAgeSeconds int)
     error` returns an error that `ErrorHandler` and `WriteProblem` render as
     401 with `WWW-Authenticate: Bearer error="insufficient_user_authentication",
     error_description="…", acr_values="…", max_age=…` (RFC 9470 §3) and an
     RFC 9457 body with code `unauthenticated` (handlers return it like any
     other error). And
     `x-required-permission: public` is valid only in a document
     whose `info.x-portun-api` is `auth`; `Middleware` skips the actor and
     authorizer checks for it and still sets the route label and operation.
     `ParseOperations` fails if `public` appears elsewhere (unit test).
  3. Security schemes: Management `bearerAuth` (JWT, B1) plus the B0
     `operatorToken` (kept until T1.8a switches authentication); Account
     `bearerAuth`; Auth API `transactionToken` (header `Authorization:
     Transaction <token>`) and `transactionCookie` (`__Host-portun_txn`),
     both optional at the start operation.
  4. JSON Schemas: `screen.schema.json` (ADR-0004 descriptor, every
     component type with its fields, `additionalProperties: false`) and
     `flow.schema.json` (ADR-0004 graph; node `config` is free-form here and
     validated by node type at publish).
  5. Generate `mgmtgen`, `authgen`, `accountgen` with the pinned ogen; the
     handlers embed the generated `UnimplementedHandler` so the build passes;
     `ErrorHandler` maps ogen's `ErrNotImplemented` to a 503 problem with code
     `unavailable` and detail "This operation is not available yet." (removed
     in T1.10a).
  6. `apitest`: add `Pending string` to `Fixture` (the matrices skip an
     operation whose fixture is pending, reporting "pending <task>");
     replace the literal list in `Fixtures()` by merging one function per
     file, each file owned afterwards by the named task:
     `fixtures_identity.go` (`identityFixtures`, T1.1a),
     `fixtures_groups.go` (T1.1b), `fixtures_credentials.go` (T1.2a),
     `fixtures_templates.go` (T1.2e), `fixtures_signing.go` (T1.3),
     `fixtures_sessions.go` (T1.4a), `fixtures_recovery.go` (T1.5d),
     `fixtures_applications.go` (T1.6a), `fixtures_secrets.go` (T1.6b),
     `fixtures_grants.go` (T1.6e), `fixtures_apis.go` (T1.6f),
     `fixtures_platform_b1.go` (T1.8a). Each file holds a pending fixture
     (`Pending: "<task>"`) for every new Management operation of its task.
     The Authentication and Account documents are added to the matrices in
     T1.10c.
- **Acceptance:** `make generate-check api-lint api-diff` and all gates pass;
  every operation in the briefs exists with the stated permission and audit
  event (a reviewer checks the tables against the documents); the matrix test
  reports each new operation as "pending <task>".

### T1.0d — Valkey platform package

- **Owner:** Backend. **Depends on:** B0. **Class:** L. Strict coverage.
- **Files owned:** `internal/platform/valkey/` (new), `internal/platform/valkey/valkeytest/`
  (new, `//go:build integration`), `deploy/compose/compose.yaml` and
  `.env.example` (Valkey service only), `docs/implementation/LOCAL-DEVELOPMENT.md`
  (Valkey section only).
- **Dependencies:** `github.com/valkey-io/valkey-go` v1.0.80 (Apache-2.0);
  `github.com/testcontainers/testcontainers-go/modules/valkey` v0.45.0 (MIT,
  tests only). Image `valkey/valkey:9.2.0@sha256:1c2b25b09f354c66fe994733acdf12fcfd4bdf6f3bd92b88a93a70378d884056`.
- **API** (ADR-0026):
  ```go
  type Config struct {
      URL            secret.String `env:"URL" required:"true"` // redis:// or rediss://
      DialTimeout    time.Duration `env:"DIAL_TIMEOUT" default:"2s"`
      CommandTimeout time.Duration `env:"COMMAND_TIMEOUT" default:"500ms"`
      BlockingPoolSize int         `env:"POOL_SIZE" default:"64"`
  }
  func Open(ctx context.Context, cfg Config, logger *slog.Logger) (*Client, error)
  func (c *Client) Close()
  func (c *Client) Ping(ctx context.Context) error
  type Key struct{ /* unexported */ }
  func (k Key) String() string
  func TenantKey(t ids.TenantID, env ids.EnvironmentID, module, kind string, parts ...string) (Key, error)
  func GroupKey(t ids.TenantID, env ids.EnvironmentID, module, group, kind string, parts ...string) (Key, error)
  func PlatformKey(module, kind string, parts ...string) (Key, error)
  func Digest(value []byte) string // base64url(SHA-256(value)), for key parts derived from user input
  func (c *Client) Get(ctx context.Context, k Key) ([]byte, bool, error)
  func (c *Client) Set(ctx context.Context, k Key, v []byte, ttl time.Duration) error   // ttl > 0 required
  func (c *Client) SetNX(ctx context.Context, k Key, v []byte, ttl time.Duration) (bool, error)
  func (c *Client) GetDel(ctx context.Context, k Key) ([]byte, bool, error)
  func (c *Client) Del(ctx context.Context, ks ...Key) (int64, error)
  func (c *Client) Expire(ctx context.Context, k Key, ttl time.Duration) (bool, error)
  func (c *Client) IncrWithTTL(ctx context.Context, k Key, ttl time.Duration) (int64, error) // INCR, sets TTL on first increment
  func (c *Client) ZAdd(ctx context.Context, k Key, score float64, member string, ttl time.Duration) error
  func (c *Client) ZRem(ctx context.Context, k Key, members ...string) error
  func (c *Client) ZRangeByScore(ctx context.Context, k Key, min, max float64, limit int) ([]string, error)
  func (c *Client) Run(ctx context.Context, s Script, keys []Key, args ...string) (Result, error)
  type Script struct{ /* unexported; registered in scripts.go */ }
  var ScriptGCRA, ScriptCompareAndDelete, ScriptCounterWithLock Script
  func Seal(dek envelope.DEK, k Key, plaintext []byte) ([]byte, error)       // AES-GCM, AAD = "portun.valkey.v1/" + key
  func OpenValue(dek envelope.DEK, k Key, ciphertext []byte) ([]byte, error) // inverse of Seal
  ```
  Errors: connection and timeout
  failures `errs.CodeUnavailable`; a missing key is `(nil, false, nil)`.
  `ScriptGCRA(keys=[state], args=[rate_per_period, period_ms, burst, cost,
  now_ms])` returns `allowed, remaining, retry_after_ms, reset_after_ms`;
  `ScriptCompareAndDelete(keys=[k], args=[expected])`;
  `ScriptCounterWithLock(keys=[counter, lock], args=[window_ms, threshold,
  lock_ms])` returns `count, locked, lock_ttl_ms`.
- **Tests:** unit tests of key builders (valid and invalid module, kind,
  parts; tenant always present; group hash tag form), sealing (tamper, key
  moved to another key, wrong DEK); integration tests against Valkey 9.2.0 for
  every operation and script (GCRA conformance table, counter lock),
  `valkeytest.New(tb) *valkey.Client` (one container per test binary, a
  logical database per test, flushed at cleanup); a test that a script only
  touches keys in `KEYS`. Fuzz `TenantKey` parts.
- **Acceptance:** gates pass; Compose stack starts Valkey with the pinned
  image and `portun` gets `PORTUN_VALKEY_URL`.

### T1.0e — Egress client

- **Owner:** Security. **Depends on:** B0. **Class:** L. Strict coverage.
- **Files owned:** `internal/platform/egress/` (new).
- **API:**
  ```go
  type Config struct {
      Timeout          time.Duration `env:"TIMEOUT" default:"10s"`
      MaxResponseBytes int64         `env:"MAX_RESPONSE_BYTES" default:"1048576"`
      AllowHTTP        bool          `env:"ALLOW_HTTP" default:"false"`      // tests only
      AllowPrivate     bool          `env:"ALLOW_PRIVATE" default:"false"`   // tests only; refused when PORTUN_ENV=production
      AllowedPorts     []int         `env:"ALLOWED_PORTS" default:"443"`
      UserAgent        string        `env:"USER_AGENT" default:"Portun"`
  }
  func New(cfg Config) (*Client, error)
  func (c *Client) Do(req *http.Request) (*http.Response, error)
  func (c *Client) HTTPClient() *http.Client
  ```
- **Behavior:** resolves the host itself and dials only checked addresses
  (`net.Dialer.Control` re-checks the connected address, defeating DNS
  rebinding); blocks loopback, private (RFC 1918, RFC 4193), link-local,
  CGNAT 100.64/10, multicast, unspecified, documentation ranges, IPv4-mapped
  forms of these and cloud metadata addresses (169.254.169.254, fd00:ec2::254);
  HTTPS only unless `AllowHTTP`; at most 3 redirects, each re-checked; response
  body wrapped to fail with `payload_too_large` past the limit; TLS 1.2+
  with system roots; proxy from the environment honored (the proxy itself is
  trusted). Errors: blocked destination `permission_denied`
  (`egress_blocked`), timeout `deadline_exceeded`.
- **Tests:** table of blocked and allowed addresses (v4, v6, mapped), DNS
  rebinding with a test resolver, redirects to blocked hosts, size limit,
  timeout with `httptest` servers (enabled through `AllowPrivate` in tests
  only, plus one test that the flag is refused in production mode).
- **Acceptance:** gates pass; forbidigo rule (T1.0a) prevents other HTTP
  clients.

### T1.0f — Spool group commit

- **Owner:** Backend. **Depends on:** B0. **Class:** L.
- **Files owned:** `internal/modules/audit/internal/spool/` (append path only),
  its tests and benchmark.
- **Work:** `Journal.Append` batches concurrent callers: the first caller
  becomes the leader, waits up to `GroupCommitWindow` (default 1 ms,
  `SpoolConfig.GroupCommitWindow`) or until `GroupCommitMax` (default 256)
  entries, writes all records, calls `fsync` once and releases every caller
  with the shared result. The guarantee is unchanged: `Append` returns only
  after the record is on disk; a write or sync failure fails every caller in
  the batch; the journal format does not change.
- **Tests:** concurrency test (1,000 goroutines, every record present once,
  order within each goroutine preserved), failure injection (sync error fails
  all callers of the batch and none of the next), crash-recovery tests of the
  existing suite pass unchanged; benchmark showing ≥ 5× throughput with 64
  concurrent callers (result in the hand-back report).
- **Acceptance:** gates pass; audit integration suites unchanged and green.

## 5. Module tasks

Each brief lists the facade it must export (exact signatures), the operations
it implements (already in the OpenAPI documents from T1.0c), the behaviors and
error codes, the tests and the acceptance criteria. "Ports" are interfaces
the task declares in its own `internal/app` package with exactly the named
provider methods (ADR-0031 rule 3).

### T1.1a — Identity: users, dynamic schema, identifiers, lifecycle, search

- **Features:** IDM-01, IDM-02, IDM-05, IDM-12. **Owner:** Backend + Database.
  **Depends on:** T1.0a–d. **Class:** L.
- **Files owned:** `internal/modules/identity/` except `doc.go`, `events.go`,
  `migrations.go`, `groups.go`, `devices.go`, `internal/group/`,
  `internal/device/`; `internal/modules/identity/identitytest/`;
  `internal/api/management/users.go`, `segments.go`;
  `internal/api/account/profile.go`; `internal/api/apitest/fixtures_identity.go`.
- **Facade** (`package identity`):
  ```go
  type Deps struct {
      DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Config *config.Module
      Invitations Invitations // port, may be nil: invitations then fail with unavailable
      Clock func() time.Time; Logger *slog.Logger
  }
  type Invitations interface { // satisfied by *authn.EmailOTP (T1.2c)
      SendMagicLink(ctx context.Context, in authn.MagicLinkInput) (authn.Challenge, error)
  }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error // kind identity.user_schema + settings below
  type Status string // StatusStaged, StatusInvited, StatusActive, StatusLocked, StatusSuspended, StatusDeprovisioned
  type IdentifierType string // IdentifierEmail, IdentifierPhone, IdentifierUsername, IdentifierCustom
  type Identifier struct { ID ids.IdentifierID; Type IdentifierType; CustomType, Value string; Masked, Verified, Primary bool; VerifiedAt *time.Time }
  type User struct {
      ID ids.UserID; EnvironmentID ids.EnvironmentID; Status Status; Guest bool
      Attributes map[string]any // plain + personal (masked unless revealed)
      Identifiers []Identifier; Locale string; LockedUntil *time.Time
      CreatedAt, UpdatedAt, StatusChangedAt time.Time; Version int64
  }
  type IdentifierInput struct { Type IdentifierType; CustomType, Value string; Verified, Primary bool }
  type CreateUserInput struct { Status Status; Guest bool; Identifiers []IdentifierInput; Attributes map[string]any; Locale string; SendInvitation bool }
  type UserPatch struct { Attributes map[string]any /* merge patch: nil value removes */; Locale *string }
  type Query struct { Filter, OrderBy string; Page page.Request; SegmentID ids.SegmentID }
  func (m *Module) CreateUser(ctx context.Context, in CreateUserInput) (User, error)
  func (m *Module) CreateUserTx(ctx context.Context, tx *audit.Tx, in CreateUserInput) (User, error)
  func (m *Module) GetUser(ctx context.Context, id ids.UserID) (User, error)            // masked
  func (m *Module) RevealUser(ctx context.Context, id ids.UserID) (User, error)         // clear; emits user.pii_revealed first
  func (m *Module) GetUserForSelf(ctx context.Context, id ids.UserID) (User, error)     // clear, audience "self" filter; emits user.pii_revealed with details.channel=self
  func (m *Module) FindByIdentifier(ctx context.Context, t IdentifierType, customType, value string) (User, error) // not_found when absent
  func (m *Module) UpdateUser(ctx context.Context, id ids.UserID, expectedVersion int64, p UserPatch, audience string) (User, error) // audience "admin" | "self"
  func (m *Module) Transition(ctx context.Context, id ids.UserID, expectedVersion int64, to Status, lockedUntil *time.Time) (User, error)
  func (m *Module) TransitionTx(ctx context.Context, tx *audit.Tx, id ids.UserID, to Status, lockedUntil *time.Time) (User, error) // no version check (protect, recovery)
  func (m *Module) DeleteUser(ctx context.Context, id ids.UserID, expectedVersion int64) error // erasure; reason from scope
  func (m *Module) AddIdentifier(ctx context.Context, id ids.UserID, in IdentifierInput) (Identifier, error)
  func (m *Module) RemoveIdentifier(ctx context.Context, userID ids.UserID, idn ids.IdentifierID) error
  func (m *Module) MarkIdentifierVerified(ctx context.Context, userID ids.UserID, idn ids.IdentifierID) (Identifier, error)
  func (m *Module) MarkIdentifierVerifiedTx(ctx context.Context, tx *audit.Tx, userID ids.UserID, idn ids.IdentifierID) (Identifier, error)
  func (m *Module) UpgradeGuestTx(ctx context.Context, tx *audit.Tx, id ids.UserID, identifiers []IdentifierInput, attrs map[string]any) (User, error)
  func (m *Module) ListUsers(ctx context.Context, q Query) ([]User, string, error) // emits user.searched first
  func (m *Module) CreateSegment(ctx context.Context, name, filter string) (Segment, error)
  func (m *Module) ListSegments(ctx context.Context, p page.Request) ([]Segment, string, error)
  func (m *Module) DeleteSegment(ctx context.Context, id ids.SegmentID, expectedVersion int64) error
  type Segment struct { ID ids.SegmentID; Name, Filter, CreatedBy string; CreatedAt time.Time; Version int64 }
  ```
  Domain events (outbox, `evt.identity.<type>`): `user_created`,
  `user_updated`, `user_status_changed`, `user_deleted` (payload: user ID,
  environment, old/new status; never personal values).
- **Settings:** `identity.email_case_insensitive` (bool, true, most specific,
  overridable); `identity.login_identifiers` (array of `email|phone|username|custom:<name>`,
  `["email","username"]`, intersection, bounded); `identity.max_identifiers_per_user`
  (int 1–50, 10, ceiling, bounded).
- **Behaviors:**
  - Personal data, blind indexes, masking and reveal exactly as ADR-0032;
    environment index key via `Auditor.EnsureSubjectKey("identity/index/<env>")`,
    user key via `EnsureSubjectKey`-equivalent inside the creating
    transaction (`keystore.SubjectKey` with rows recorded).
  - Validation against the published `identity.user_schema` (bundle of the
    context): types `string|integer|number|boolean|date|array|object`,
    formats `email|uri|e164|bcp47`, `required`, `enum`, `max_length`;
    unknown attributes rejected (`validation_failed`, pointer
    `/attributes/<name>`); audiences: admin writes everything,
    self writes only `write` audiences containing `self`; reads filtered by
    `read` audiences.
  - Uniqueness of identifiers and `unique` attributes through the unique
    constraints; a violation is `conflict` with pointer to the field and no
    hint whether the other user exists in another environment.
  - Lifecycle transitions allowed: staged→invited|active|deprovisioned;
    invited→active|deprovisioned; active→locked|suspended|deprovisioned;
    locked→active|suspended|deprovisioned; suspended→active|deprovisioned;
    deprovisioned→(none). Others: `validation_failed` code `invalid_transition`.
    Each transition evaluates the schema's `lifecycle.transitions[...].guard`
    (CEL via `Bundle.Eval`), records `user.status_changed` and emits the event
    (the hook for Actions in B5 and for webhooks).
  - `locked` with `lockedUntil` auto-expires: reads treat a lock past its
    `locked_until` as `active`; the next write normalizes it (audited).
  - Erasure: deletes identifiers, unique values, user row, shreds the user key
    (`keystore.ShredSubject`), records `user.deleted`, emits `user_deleted`
    (authn, session, oauth react in their tasks).
  - Filter grammar (plan 10 §4.3): `attr op value` joined by `and`/`or`,
    parentheses, `not`; operators per ADR-0032; attributes `status`,
    `created_at`, `updated_at`, `guest`, `identifiers.<type>`, `email`,
    `email.domain`, `attributes.<name>`; translated to parameterized SQL only
    (no string concatenation of values); max 20 clauses, max length 1,024.
    Parser in `internal/filter` with a fuzz target.
  - Invitations: `CreateUser` with `SendInvitation` and status `invited`
    calls `Invitations.SendMagicLink` (purpose `invitation`) after commit.
- **Operations** (Management API, `/v1/environments/{environment_id}` prefix):

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/users` | `listUsers` | management.users.read | `user.searched` |
  | POST `/users` | `createUser` | management.users.write | `user.created` (companion `identifier.added`) |
  | GET `/users/{user_id}` | `getUser` | management.users.read | none |
  | PATCH `/users/{user_id}` | `updateUser` | management.users.write | `user.updated` |
  | DELETE `/users/{user_id}` | `deleteUser` | management.users.write (reason required) | `user.deleted` |
  | POST `/users/{user_id}:transition` | `transitionUser` | management.users.lifecycle | `user.status_changed` |
  | POST `/users/{user_id}:reveal` | `revealUser` | management.users.reveal | `user.pii_revealed` |
  | POST `/users/{user_id}/identifiers` | `addIdentifier` | management.users.write | `identifier.added` |
  | DELETE `/users/{user_id}/identifiers/{identifier_id}` | `removeIdentifier` | management.users.write | `identifier.removed` |
  | POST `/users/{user_id}/identifiers/{identifier_id}:mark-verified` | `markIdentifierVerified` | management.users.write (reason required) | `identifier.verified` |
  | GET `/user-segments` | `listSegments` | management.segments.read | none |
  | POST `/user-segments` | `createSegment` | management.segments.write | `segment.created` |
  | DELETE `/user-segments/{segment_id}` | `deleteSegment` | management.segments.write | `segment.deleted` |
  | GET `/user-schema` | `getUserSchema` | management.users.read | none |
  | PUT `/user-schema` | `putUserSchema` | management.users.write (If-Match) | `config.bundle_published` (companion `config.draft_saved`) |

  Account API: GET `/v1/me` `getMyProfile` (account.profile.read,
  `user.pii_revealed`), PATCH `/v1/me` `updateMyProfile`
  (account.profile.write, `user.updated`).
  **Resources:** User `{id, environment_id, status, guest, attributes, identifiers[{id, type, custom_type, value, masked, verified, verified_at, primary}], locale, locked_until, created_at, updated_at, status_changed_at, version}`;
  CreateUser `{status?, guest?, identifiers[{type, custom_type?, value, verified?, primary?}], attributes?, locale?, send_invitation?}`;
  UpdateUser (merge patch) `{attributes?, locale?}`; Transition `{to, locked_until?}`;
  Segment `{id, name, filter, created_by, created_at, version}`;
  UserSchema `{spec, version}` (spec as §3.2).
- **Tests:** unit (filter parser and SQL translation table, masking, schema
  validation, transition table, normalization of emails/phones/usernames with
  PRECIS and IDNA cases, property test: normalize is idempotent and equal
  inputs map to equal blind indexes); integration scenario suite in
  `identitytest` (create/read/update/delete, uniqueness across concurrent
  creates, reveal audited before data returned, erasure makes audit diffs
  unreadable and lookups fail, guest upgrade, lock expiry, segments, RLS and
  environment isolation, reconciliation); fuzz `FuzzParseFilter`; Management
  and Account fixtures. `// Covers: IDM-01, IDM-02, IDM-05, IDM-12`.
- **Acceptance:** gates pass; every operation's fixture real; a database
  dump of a test shows no plaintext identifier or personal attribute (test
  greps the raw tables for the test values).

### T1.1b — Identity: groups and devices

- **Features:** IDM-03, IDM-14. **Owner:** Backend. **Depends on:** T1.0a–d.
  **Class:** L.
- **Files owned:** `internal/modules/identity/groups.go`, `devices.go`,
  `internal/modules/identity/internal/group/`, `internal/device/`;
  `internal/api/management/groups.go`, `devices.go`;
  `internal/api/account/devices.go`; `internal/api/apitest/fixtures_groups.go`.
- **Facade:**
  ```go
  type Groups struct{ /* … */ }
  type GroupDeps struct { DB *db.DB; Auditor *audit.Auditor; Bus *bus.Bus; Clock func() time.Time; Logger *slog.Logger }
  func NewGroups(d GroupDeps) (*Groups, error)
  type Group struct { ID ids.GroupID; Name, Description string; Type GroupType; Rule string; MemberCount int; CreatedAt, UpdatedAt time.Time; Version int64 }
  type GroupType string // GroupStatic, GroupDynamic
  type GroupInput struct { Name, Description string; Type GroupType; Rule string }
  type GroupPatch struct { Name, Description, Rule *string }
  type Member struct { Type string /* user|group */; ID string; Source string; AddedAt time.Time }
  func (g *Groups) Create(ctx context.Context, in GroupInput) (Group, error)
  func (g *Groups) Get(ctx context.Context, id ids.GroupID) (Group, error)
  func (g *Groups) List(ctx context.Context, p page.Request) ([]Group, string, error)
  func (g *Groups) Update(ctx context.Context, id ids.GroupID, expectedVersion int64, p GroupPatch) (Group, error)
  func (g *Groups) Delete(ctx context.Context, id ids.GroupID, expectedVersion int64) error
  func (g *Groups) AddMember(ctx context.Context, id ids.GroupID, m Member) error   // static groups only
  func (g *Groups) RemoveMember(ctx context.Context, id ids.GroupID, memberType, memberID string) error
  func (g *Groups) ListMembers(ctx context.Context, id ids.GroupID, p page.Request) ([]Member, string, error)
  func (g *Groups) GroupsOf(ctx context.Context, user ids.UserID) ([]Group, error) // transitive through nested groups
  func (g *Groups) Recompute(ctx context.Context, id ids.GroupID) (added, removed int, err error)
  func (g *Groups) Run(ctx context.Context) error // consumes evt.identity.user_* and recomputes affected dynamic groups
  type Devices struct{ /* … */ }
  type DeviceDeps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Clock func() time.Time; Logger *slog.Logger }
  func NewDevices(d DeviceDeps) (*Devices, error)
  type Device struct { ID ids.DeviceID; UserID ids.UserID; Name, Platform string; Trusted bool; TrustedUntil *time.Time; Attributes, Posture map[string]any; Status string; FirstSeenAt, LastSeenAt time.Time; Version int64 }
  type ObserveInput struct { UserID ids.UserID; CookieToken secret.String /* empty: new device */; UserAgent string; IP netip.Addr; Platform string }
  func (d *Devices) Observe(ctx context.Context, in ObserveInput) (dev Device, cookieToken secret.String, isNew bool, err error)
  func (d *Devices) Get(ctx context.Context, id ids.DeviceID) (Device, error)
  func (d *Devices) ListForUser(ctx context.Context, user ids.UserID, p page.Request) ([]Device, string, error)
  func (d *Devices) SetTrust(ctx context.Context, id ids.DeviceID, expectedVersion int64, trusted bool, until *time.Time) (Device, error)
  func (d *Devices) Remove(ctx context.Context, id ids.DeviceID, expectedVersion int64) error
  func (d *Devices) UpdatePosture(ctx context.Context, id ids.DeviceID, posture map[string]any) (Device, error)
  ```
- **Behaviors:** dynamic group rules are CEL boolean expressions over
  `user` (status, guest, attributes (plain only), identifiers' types and
  verified flags, email domain) compiled with a dedicated CEL environment in
  `internal/group` (cost limit 10,000; type-checked on create/update,
  `validation_failed` pointer `/rule`); recompute materializes members with
  `source = 'rule'` in batches of 500 users per transaction, each audited
  (`group.membership_recomputed` with added/removed counts and rows);
  nesting: a group can contain groups (static only), cycles rejected
  (`conflict`, `group_cycle`), depth ≤ 10; device cookie
  `__Host-portun_dev` (random 256-bit, hash stored), `last_seen_at` written
  at most once per hour per device (each write audited
  `device.updated`), last IP encrypted under the user key; `Observe` on an
  unknown cookie or none registers a new device (`device.registered`) and
  emits `evt.identity.device_registered` (T1.9a sends the new-device
  notification).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/groups` | `listGroups` | management.groups.read | none |
  | POST `/groups` | `createGroup` | management.groups.write | `group.created` |
  | GET `/groups/{group_id}` | `getGroup` | management.groups.read | none |
  | PATCH `/groups/{group_id}` | `updateGroup` | management.groups.write | `group.updated` |
  | DELETE `/groups/{group_id}` | `deleteGroup` | management.groups.write | `group.deleted` |
  | GET `/groups/{group_id}/members` | `listGroupMembers` | management.groups.read | none |
  | POST `/groups/{group_id}/members` | `addGroupMember` | management.groups.write | `group.member_added` |
  | DELETE `/groups/{group_id}/members/{member_type}/{member_id}` | `removeGroupMember` | management.groups.write | `group.member_removed` |
  | GET `/users/{user_id}/groups` | `listUserGroups` | management.groups.read | none |
  | GET `/users/{user_id}/devices` | `listUserDevices` | management.devices.read | none |
  | PATCH `/devices/{device_id}` | `updateDevice` | management.devices.write | `device.updated` |
  | DELETE `/devices/{device_id}` | `removeDevice` | management.devices.write | `device.removed` |

  Account API: GET `/v1/me/devices` `listMyDevices` (account.devices.read,
  none), DELETE `/v1/me/devices/{device_id}` `removeMyDevice`
  (account.devices.write, `device.removed`).
  **Resources:** Group `{id, name, description, type, rule, member_count, created_at, updated_at, version}`;
  Member `{type, id, source, added_at}`; Device `{id, user_id, name, platform, trusted, trusted_until, attributes, posture, status, first_seen_at, last_seen_at, version}`;
  UpdateDevice (merge patch) `{name?, trusted?, trusted_until?}`.
- **Tests:** CEL rule table, nested membership and cycle detection,
  recompute on user change (event-driven, with the bus embedded), device
  observation (new, known, cookie theft across users rejected), posture
  update, isolation, reconciliation. `// Covers: IDM-03, IDM-14`.
- **Acceptance:** gates pass; dynamic membership converges within one
  recompute after a user change (test).

### T1.2a — Passwords and breached-password detection

- **Features:** AUTH-01, AUTH-02. **Owner:** Security. **Depends on:**
  T1.0a–e. **Class:** L (AUTH-01, offline AUTH-02), X (online range API).
  Strict coverage.
- **Files owned:** `internal/modules/authn/passwords.go`, `breached.go`,
  `password_settings.go` (`passwordSettings()`, stub from T1.0a),
  `credentials.go` (listing and removal across all credential types),
  `internal/modules/authn/internal/password/` (with its own repository code
  for `authn.credentials` rows of type `password` and for
  `password_history`), `internal/breached/`, `internal/listing/` (read-only
  queries for `Credentials`), `internal/modules/authn/authntest/password.go`
  and `authntest/doc.go` (other T1.2 tasks add their own files there),
  `cmd/portunctl` subcommand `breached build` (new file
  `cmd/portunctl/breached.go` plus the command table entry),
  `internal/modules/authn/internal/breached/testdata/common-100k.bin` and
  `NOTICE` entry, `internal/api/management/credentials.go`,
  `internal/api/account/credentials.go`,
  `internal/api/apitest/fixtures_credentials.go`.
- **Dependencies:** `golang.org/x/crypto` v0.58.0 (BSD-3), `golang.org/x/text`
  v0.44.0 (BSD-3), both already in the module graph. Common-password list:
  SecLists `Passwords/Common-Credentials/100k-most-used-passwords-NCSC.txt`
  (MIT), attribution in `NOTICE`.
- **Facade:**
  ```go
  type PasswordDeps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Config *config.Module; Valkey *valkey.Client; Egress *egress.Client; Clock func() time.Time; Logger *slog.Logger; BreachedFilterPath string }
  type CredentialType string // CredentialPassword, CredentialTOTP, CredentialHOTP, CredentialRecoveryCodes, CredentialWebAuthn
  type Credential struct { ID ids.CredentialID; UserID ids.UserID; Type CredentialType; Status, Name string; Details map[string]any; CreatedAt time.Time; LastUsedAt *time.Time; Version int64 }
  type Passwords struct{ /* … */ }
  func NewPasswords(d PasswordDeps) (*Passwords, error)
  type SetReason string // SetEnroll, SetChange, SetReset, SetAdminReset
  type PolicyViolation struct { Code, Message string } // too_short, too_long, missing_class, breached, reused, contains_identifier
  func (p *Passwords) Check(ctx context.Context, user ids.UserID, password secret.String, identifiers []string) ([]PolicyViolation, error)
  func (p *Passwords) SetTx(ctx context.Context, tx *audit.Tx, user ids.UserID, password secret.String, reason SetReason) (Credential, error) // checks policy; validation_failed with violations
  func (p *Passwords) Verify(ctx context.Context, user ids.UserID, password secret.String) (VerifyResult, error)
  func (p *Passwords) VerifyAbsent(ctx context.Context, password secret.String) // burns one hash for unknown users
  type VerifyResult struct { OK, Expired bool; CredentialID ids.CredentialID }
  func (p *Passwords) Breached(ctx context.Context, password secret.String) (bool, error)
  type Credentials struct{ /* … */ }
  func NewCredentials(d PasswordDeps) (*Credentials, error)
  func (c *Credentials) List(ctx context.Context, user ids.UserID) ([]Credential, error)
  func (c *Credentials) Remove(ctx context.Context, user ids.UserID, id ids.CredentialID, expectedVersion int64) error
  func (c *Credentials) Run(ctx context.Context) error // consumes evt.identity.user_deleted: deletes the user's rows (audited)
  ```
- **Behaviors:** ADR-0012 in full (PRECIS, pepper, Argon2id parameters,
  semaphore, rehash on login, dummy hash, history, expiry, policies);
  `contains_identifier` rejects passwords containing the user's email local
  part or username (case-insensitive, length ≥ 4); admin reset
  (`POST …/users/{user_id}/password:reset`, body `{mode:
  "set_temporary"|"send_link", password?}`): `set_temporary` marks the
  credential `must_change` in `public_data` (flow forces a change), `send_link`
  is handled in the Management handler through its `Recovery` port
  (`*flow.Module.IssueRecoveryLink`, T1.5d; port field written by T1.0c)
  and records `recovery.link_issued_by_admin`. Breached:
  offline filter (fuse filter file format: magic `PBF1`, seed, segment
  parameters, fingerprints; loader verifies a SHA-256 trailer) then online
  when the setting says `online`. `portunctl breached build --in <hibp.txt>
  --out <file>` streams the HIBP format (`SHA1:count` lines).
- **Settings:** as ADR-0012 (`authn.password.min_length`, `max_length`,
  `required_classes`, `history_count`, `expiry_days`, `breached_check`,
  `argon2`).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/users/{user_id}/credentials` | `listUserCredentials` | management.credentials.read | none |
  | DELETE `/users/{user_id}/credentials/{credential_id}` | `removeUserCredential` | management.credentials.write (reason required) | `credential.removed` |
  | POST `/users/{user_id}/password:reset` | `resetUserPassword` | management.credentials.write (reason required) | `password.reset_by_admin` |

  Account API: GET `/v1/me/credentials` `listMyCredentials`
  (account.credentials.read, none); DELETE `/v1/me/credentials/{credential_id}`
  `removeMyCredential` (account.credentials.write, `credential.removed`;
  requires a token with `auth_time` within 300 s, else a 401 challenge
  returned as `apimw.StepUpRequired("", 300)`, RFC 9470). Password change
  by the user is a flow (T1.5d), not an API call.
  **Resources:** Credential `{id, type, name, status, created_at, last_used_at, details}`
  (details per type, never secret); ResetPassword `{mode, password?}`.
- **Tests:** PRECIS vectors (RFC 8265 examples), Argon2id known-answer test
  with fixed salt, pepper changes the hash, rehash on parameter change,
  constant-time path (unknown user takes a hash), policies table, history,
  expiry with synctest, breached offline filter (false-positive rate measured
  on 1M random strings < 0.5 %, every corpus entry found), online client
  against an `httptest` range server (padding ignored, timeout falls back),
  `portunctl breached build` round trip, fuzz the filter loader, erasure
  removes credentials, benchmark `BenchmarkVerify` (report ns/op).
  `// Covers: AUTH-01, AUTH-02`.
- **Acceptance:** gates pass; online check labelled "live verification
  pending" in the tracker (class X); no plaintext or hash material in logs
  (test with a capturing handler).

### T1.2b — TOTP, HOTP and recovery codes

- **Features:** AUTH-06 (and the recovery-code credential used by AUTH-08,
  owned by T1.5d). **Owner:** Security. **Depends on:** T1.0a–d. **Class:** L.
  Strict coverage.
- **Files owned:** `internal/modules/authn/otpapps.go` (TOTP, HOTP),
  `recoverycodes.go`, `oath_settings.go` (`oathSettings()`, stub from T1.0a),
  `internal/modules/authn/internal/oath/`, `internal/recovery/`,
  `authntest/oath.go`. (No API operations: enrollment and verification run
  in flows.)
- **Facade:**
  ```go
  type TOTP struct{ /* … */ }
  type OATHDeps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Config *config.Module; Clock func() time.Time; Logger *slog.Logger }
  func NewTOTP(d OATHDeps) (*TOTP, error)
  type Enrollment struct { CredentialID ids.CredentialID; Secret secret.String /* base32 */; URI secret.String /* otpauth:// */ }
  func (t *TOTP) Begin(ctx context.Context, user ids.UserID, accountLabel, issuer string) (Enrollment, error) // pending credential
  func (t *TOTP) Confirm(ctx context.Context, user ids.UserID, id ids.CredentialID, code secret.String) (Credential, error)
  func (t *TOTP) Verify(ctx context.Context, user ids.UserID, code secret.String) (ids.CredentialID, error) // unauthenticated on failure
  type HOTP struct{ /* … */ }
  func NewHOTP(d OATHDeps) (*HOTP, error)
  func (h *HOTP) Import(ctx context.Context, user ids.UserID, seed secret.Bytes, counter uint64, digits int, name string) (Credential, error) // hardware tokens
  func (h *HOTP) Verify(ctx context.Context, user ids.UserID, code secret.String) (ids.CredentialID, error)
  type RecoveryCodes struct{ /* … */ }
  func NewRecoveryCodes(d OATHDeps) (*RecoveryCodes, error)
  func (r *RecoveryCodes) GenerateTx(ctx context.Context, tx *audit.Tx, user ids.UserID) ([]secret.String, Credential, error)
  func (r *RecoveryCodes) Redeem(ctx context.Context, user ids.UserID, code secret.String) error
  func (r *RecoveryCodes) Remaining(ctx context.Context, user ids.UserID) (int, error)
  ```
- **Behaviors:** ADR-0012 (TOTP/HOTP parameters, last-step replay protection
  stored in `public_data.last_step` with an audited `credential.used` write,
  HOTP look-ahead 10 and counter update, recovery code format and hashing);
  the server returns the `otpauth://` URI and the base32 secret only; the
  renderer draws the QR code (`totp_enroll` component, T1.7b). Verification
  uses `crypto.OTPHMAC` (ADR-0012 S1; if the owner declines,
  SHA-256 only).
- **Tests:** RFC 4226 Appendix D and RFC 6238 Appendix B vectors (SHA1,
  SHA256, SHA512), window and replay, HOTP resync, recovery codes single use
  and regeneration, constant-time compare, enrollment pending → confirmed,
  integration with audit and RLS. `// Covers: AUTH-06`.
- **Acceptance:** gates pass; all RFC vectors pass.

### T1.2c — Email OTP and magic links

- **Features:** AUTH-03. **Owner:** Security + Backend. **Depends on:**
  T1.0a–d. **Class:** E (Mailpit). Strict coverage.
- **Files owned:** `internal/modules/authn/emailotp.go`, `otp_settings.go`
  (`otpSettings()`, stub from T1.0a),
  `internal/modules/authn/internal/otp/`, `authntest/emailotp.go`.
- **Facade:**
  ```go
  type Mailer interface { // satisfied by *messaging.Module (T1.2e)
      SendEmail(ctx context.Context, in messaging.Email) error
  }
  type EmailOTP struct{ /* … */ }
  type EmailOTPDeps struct { Auditor *audit.Auditor; Config *config.Module; Valkey *valkey.Client; Mail Mailer; Clock func() time.Time; Logger *slog.Logger }
  func NewEmailOTP(d EmailOTPDeps) (*EmailOTP, error)
  type Purpose string // PurposeLogin, PurposeVerify, PurposeRecovery, PurposeInvitation, PurposeSignup
  type OTPInput struct { UserID ids.UserID /* zero for sign-up */; Email secret.String; Purpose Purpose; TransactionID ids.TransactionID; Locale string }
  type MagicLinkInput struct { OTPInput; BindingHash []byte /* transaction cookie hash; nil = cross-device allowed */; LinkBase string /* https://<host>/login/magic */ }
  type Challenge struct { ID ids.ChallengeID; ExpiresAt time.Time }
  type ChallengeResult struct { UserID ids.UserID; Email secret.String; Purpose Purpose; TransactionID ids.TransactionID }
  func (e *EmailOTP) SendCode(ctx context.Context, in OTPInput) (Challenge, error)
  func (e *EmailOTP) VerifyCode(ctx context.Context, id ids.ChallengeID, code secret.String) (ChallengeResult, error)
  func (e *EmailOTP) SendMagicLink(ctx context.Context, in MagicLinkInput) (Challenge, error)
  func (e *EmailOTP) RedeemMagicLink(ctx context.Context, token secret.String, bindingHash []byte) (ChallengeResult, error)
  func (e *EmailOTP) Status(ctx context.Context, id ids.ChallengeID) (string, error) // pending | redeemed | expired (cross-device polling)
  ```
- **Behaviors:** ADR-0012 (length, TTL, attempts, HMAC storage, constant-time
  compare); after `max_attempts` failures the challenge is deleted
  (`otp.failed` with `details.exhausted=true`); resend limited to one per 30 s
  and 5 per challenge lifetime per user (Valkey counter); same-device magic
  link: redeem succeeds only with the matching binding hash, otherwise it is
  marked `redeemed_elsewhere` and the original transaction's `Status` becomes
  `redeemed` (cross-device approval) only when the link was issued with nil
  binding (tenant setting `authn.magic_link.cross_device`, default true); a
  redeemed link cannot be reused (GETDEL); emails use templates
  `authn.otp_code` and `authn.magic_link` (default templates provided by
  T1.2e); `otp.sent`/`magic_link.sent` with recipient fingerprint only.
- **Settings:** `authn.otp.length`, `authn.otp.ttl_seconds`,
  `authn.otp.max_attempts`, `authn.magic_link.ttl_seconds`,
  `authn.magic_link.cross_device` (ADR-0012 values).
- **Tests:** unit (code generation distribution chi-square sanity, no modulo
  bias, attempts, expiry with synctest, binding); integration with Valkey and
  Mailpit (`axllent/mailpit:v1.34.0@sha256:23a2ef85bc50853ab3093645d1d64679afd8887e89da5e48a88940c172591a4e`
  as a testcontainer; the test reads the email through Mailpit's API and
  completes the challenge); fuzz the magic-link token parser.
  `// Covers: AUTH-03`.
- **Acceptance:** gates pass; codes never appear in logs or audit records
  (tests capture both).

### T1.2d — Passkeys / WebAuthn

- **Features:** AUTH-05. **Owner:** Security. **Depends on:** T1.0a–d.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/authn/passkeys.go`, `mds.go`,
  `passkey_settings.go` (`passkeySettings()`, stub from T1.0a),
  `internal/modules/authn/internal/passkey/`,
  `authntest/passkey.go`, `cmd/portunctl/authn_mds.go` (+ command entry).
- **Dependencies:** `github.com/go-webauthn/webauthn` v0.18.2 (BSD-3) and its
  transitive modules (ADR-0027).
- **Facade:**
  ```go
  type Passkeys struct{ /* … */ }
  type PasskeyDeps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Config *config.Module; Clock func() time.Time; Logger *slog.Logger }
  func NewPasskeys(d PasskeyDeps) (*Passkeys, error)
  type PasskeyUser struct { ID ids.UserID; Name, DisplayName string } // name/display from the flow (not stored by authn)
  type CeremonyState []byte // sealed by authn, kept in the flow transaction
  func (p *Passkeys) BeginRegistration(ctx context.Context, u PasskeyUser, origin string) (options json.RawMessage, st CeremonyState, err error)
  func (p *Passkeys) FinishRegistration(ctx context.Context, u PasskeyUser, st CeremonyState, response json.RawMessage, origin, name string) (Credential, error)
  func (p *Passkeys) BeginLogin(ctx context.Context, user *ids.UserID /* nil: discoverable, conditional UI */, origin string) (options json.RawMessage, st CeremonyState, err error)
  func (p *Passkeys) FinishLogin(ctx context.Context, st CeremonyState, response json.RawMessage, origin string) (PasskeyLogin, error)
  type PasskeyLogin struct { UserID ids.UserID; CredentialID ids.CredentialID; UserVerified, BackupEligible, BackupState bool; AAGUID string }
  func (p *Passkeys) ImportMDS(ctx context.Context, blob []byte, importedBy string) (serial int64, err error) // platform context
  ```
- **Behaviors:** ADR-0027 in full (RP ID and origins per host, user handle,
  policies, sign counter and clone suspicion, backup flags, conditional UI
  options, MDS3 import and verification against the pinned FIDO root,
  `allowed_aaguids`, `require_metadata`); `CeremonyState` is the library's
  session data sealed with the environment key (`valkey.Seal`-style AES-GCM,
  AAD `"portun.passkey.v1"`); every login updates sign count and
  `last_used_at` (audited `credential.used`).
- **Settings:** ADR-0027 `authn.webauthn.*`.
- **Tests:** fixtures recorded from Chrome virtual authenticators (none and
  packed attestation, ES256 and RS256), discoverable login, wrong origin, wrong
  RP ID, replayed challenge, counter regression, AAGUID allow-list, MDS blob
  signed by a test root (valid, expired `nextUpdate`, revoked authenticator
  status), fuzz the wrapper's parsing of `clientDataJSON`,
  `authenticatorData` and attestation objects, isolation. End-to-end
  passkey journeys are in T1.10b. `// Covers: AUTH-05`.
- **Acceptance:** gates pass; MDS download job is not built (offline import
  only); class L recorded.

### T1.2e — Messaging: template engine, localization and email dispatch

- **Features:** DYN-10. **Owner:** Backend. **Depends on:** T1.0a–d.
  **Class:** L.
- **Files owned:** `internal/modules/messaging/` except `doc.go`,
  `events.go`; `internal/modules/messaging/messagingtest/`;
  `internal/platform/bus/` (only: new stream `MESSAGES`, subjects
  `msg.<tenant TypeID>`, `WorkQueuePolicy`, `MaxAge` 1 h, constant
  `StreamMessages` and `MessageSubject(tenant)`; with tests);
  `internal/api/management/templates.go`;
  `internal/api/apitest/fixtures_templates.go`.
- **Facade:**
  ```go
  type Deps struct { Config *config.Module; Auditor *audit.Auditor; Bus *bus.Bus; SMTP SMTPConfig; Clock func() time.Time; Logger *slog.Logger }
  type SMTPConfig struct {
      Host string `env:"HOST" required:"true"`; Port int `env:"PORT" default:"587"`
      Username string `env:"USERNAME"`; Password secret.String `env:"PASSWORD"`
      TLS string `env:"TLS" default:"starttls"` // starttls | implicit | none (none refused when PORTUN_ENV=production)
      From string `env:"FROM" required:"true"`; Timeout time.Duration `env:"TIMEOUT" default:"10s"`
  }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error // kinds messaging.template, messaging.text; settings below
  type Email struct { To secret.String; Template, Locale string; Data map[string]any; Subject string /* data subject for audit */ }
  type Rendered struct { Subject, HTML, Text, Locale string }
  func (m *Module) Render(ctx context.Context, template, locale string, data map[string]any) (Rendered, error)
  func (m *Module) Text(ctx context.Context, locale, key string, args map[string]any) (string, error)
  func (m *Module) Negotiate(ctx context.Context, candidates []string) string // ordered: user choice, ui_locales, saved, org, app, Accept-Language, tenant default (plan 21 §2)
  func (m *Module) Direction(locale string) string // "rtl" | "ltr"
  func (m *Module) SendEmail(ctx context.Context, in Email) error // renders, seals, publishes to MESSAGES; returns after the publish ack
  func (m *Module) RunDispatcher(ctx context.Context) error       // durable consumer "messaging-dispatch": opens, sends via SMTP, acks; message.sent / message.failed
  ```
- **Behaviors:** templates use `html/template` for HTML and `text/template`
  for text and subject, parsed at publish, executed with a fixed function map
  (`message` (ICU), `escape`, `date`, `number`) and no others; output is
  written to a buffer limited to 64 KiB (exceeding it fails the render), and
  data passed to a template is limited to 1,000 list items and 16 KiB of
  strings, which bounds execution time (Go templates cannot be interrupted). ICU
  MessageFormat subset implemented in `internal/icu`: `{arg}`,
  `{n, number}`, `{d, date, short|medium|long}`, `{n, plural, =0 {…} one
  {…} other {…}}` with `#`, `{g, select, …}`, `{n, selectordinal, …}`,
  apostrophe quoting; plural categories from `golang.org/x/text/feature/plural`
  for every CLDR locale (so 40+ locales work); date and number formatting via
  `golang.org/x/text/message` and `golang.org/x/text/language`. Built-in
  catalogs: `en` (source), `de`, `fr`, `es`, `ar` (RTL), `ja` in
  `internal/catalog/*.json`, covering every key used by B1 screens and emails
  (the full 40+ locale content is UX-26 in B4), plus pseudo-locale
  `en-XA` (accented, +40 % length) and `ar-XB` (mirrored) generated at
  runtime. Lookup order: environment `messaging.text` object → built-in
  catalog → `en`. Built-in email templates (overridable by
  `messaging.template` objects of the same name): `authn.otp_code`,
  `authn.magic_link`, `authn.recovery_completed`, `identity.invitation`,
  `identity.verify_email`, `protect.new_device`, `protect.locked_out`,
  `protect.refresh_reuse`. Email payloads on the bus are sealed with the tenant key
  `messaging/<env>` (AES-GCM), contain no plaintext address outside the
  seal, and expire after 1 h; failures retry with backoff 5 attempts then
  `message.failed`.
- **Settings:** `messaging.default_locale` (`en`), `messaging.locales`
  (array, `["en"]`, union, additive), `messaging.from_name` (`""`).
- **Operations:** POST `/v1/environments/{environment_id}/templates:preview`
  `previewTemplate` (management.templates.read, none). **Resources:**
  Preview request `{template, locale, data}`; response `{subject, html, text, locale, dir}`.
- **Tests:** ICU parser and formatter tables (en, de, ar, ja, pl plurals —
  Polish has `few`/`many`), select and ordinal, escaping in HTML templates
  (XSS payload in data stays escaped), template limits, negotiation order
  (every step of plan 21 §2 including `ui_locales`), RTL direction, dispatch
  through embedded NATS to Mailpit (container) with retry and dead letter,
  fuzz ICU parser. `// Covers: DYN-10`.
- **Acceptance:** gates pass; email body never logged; pseudo-locales render
  every built-in key.

### T1.3 — Signing keys, rotation and JWKS

- **Features:** SESS-04. **Owner:** Security. **Depends on:** T1.0a–c.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/signing/` except `doc.go`, `events.go`,
  `migrations.go`; `internal/modules/signing/signingtest/`;
  `internal/api/management/signing_keys.go`;
  `internal/api/apitest/fixtures_signing.go`.
- **Dependencies:** `github.com/go-jose/go-jose/v4` v4.1.9 (Apache-2.0).
- **Facade:**
  ```go
  type Deps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; KMS kms.KMS; Config *config.Module; Bus *bus.Bus; Clock func() time.Time; Logger *slog.Logger }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error
  type Key struct { ID ids.KeyID; Alg, Status, Mode string; PublicJWK json.RawMessage; CreatedAt time.Time; ActivatesAt, DeactivatesAt, UnpublishesAt, RevokedAt *time.Time; Version int64 }
  func (m *Module) Sign(ctx context.Context, alg string, claims any, typ string) (string, ids.KeyID, error) // compact JWS; activates a key for alg on first use
  func (m *Module) Verify(ctx context.Context, token string, algs []string, typ string, dst any) (ids.KeyID, error) // our own tokens only; unauthenticated on failure
  func (m *Module) JWKS(ctx context.Context) (json.RawMessage, error)
  func (m *Module) List(ctx context.Context, p page.Request) ([]Key, string, error)
  func (m *Module) Create(ctx context.Context, alg string) (Key, error)            // as "next"
  func (m *Module) Rotate(ctx context.Context, id ids.KeyID, expectedVersion int64) (Key, error) // activate next now (or create+activate)
  func (m *Module) Revoke(ctx context.Context, id ids.KeyID, expectedVersion int64) (Key, error) // emergency; reason from scope
  func (m *Module) RunRotation(ctx context.Context) error // worker, ADR-0006 schedule, all environments with keys
  func (m *Module) Run(ctx context.Context) error         // cache invalidation consumer (evt.signing.keys_changed)
  ```
- **Behaviors:** ADR-0006 exactly. `Sign` marshals claims with
  `encoding/json`, header `{alg, kid, typ}`; RSA keys 3072 bits; EdDSA
  Ed25519; ECDSA P-256 with R‖S signatures. Platform keys (zero tenant)
  are not used in B1.
- **Settings:** `signing.default_alg` (`ES256`), `signing.rotation_days`
  (90), `signing.prepublish_seconds` (86400), `signing.mode` (`software`,
  platform `locked`).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/signing-keys` | `listSigningKeys` | management.signing_keys.read | none |
  | POST `/signing-keys` | `createSigningKey` | management.signing_keys.write | `signing.key_created` |
  | POST `/signing-keys/{key_id}:rotate` | `rotateSigningKey` | management.signing_keys.write | `signing.key_activated` (companions `signing.key_created`, `signing.key_retired`) |
  | POST `/signing-keys/{key_id}:revoke` | `revokeSigningKey` | management.signing_keys.write (reason required) | `signing.key_revoked` (companions `signing.key_created`, `signing.key_activated`) |

  **Resources:** SigningKey `{id, alg, status, mode, public_jwk, created_at, activates_at, deactivates_at, unpublishes_at, revoked_at, version}`;
  CreateSigningKey `{alg}`.
- **Tests:** sign/verify for each algorithm, JWKS content and order through
  the whole lifecycle with synctest (next published a day before signing,
  retiring kept until tokens expire), revocation removes immediately and
  rejects tokens, KMS mode with local KMS (ES256 only, other algs
  `validation_failed`), concurrent rotation workers (advisory lock: one
  rotation), crypto-shred: destroyed KEK makes keys unusable, private key
  never in logs, records or responses (test scans them), fuzz `Verify` input.
  `// Covers: SESS-04`.
- **Acceptance:** gates pass.

### T1.4a — SSO sessions

- **Features:** SESS-01, SESS-02. **Owner:** Backend. **Depends on:**
  T1.0a–d. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/session/` except `doc.go`, `events.go`,
  `migrations.go`, `bff.go`, `internal/bff/`; `internal/modules/session/sessiontest/`;
  `internal/api/management/sessions.go`; `internal/api/account/sessions.go`;
  `internal/api/apitest/fixtures_sessions.go`.
- **Facade:**
  ```go
  type Deps struct { DB *db.DB; Auditor *audit.Auditor; Keystore *keystore.Store; Config *config.Module; Valkey *valkey.Client; Bus *bus.Bus; Clock func() time.Time; Logger *slog.Logger }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error // kind session.policy, settings
  type Session struct { ID ids.SessionID; UserID ids.UserID; ACR string; AMR []string; AuthTime, CreatedAt, LastSeenAt, IdleExpiresAt, AbsoluteExpiresAt time.Time; DeviceID ids.DeviceID; Guest bool; Clients []SessionClient; RevokedAt *time.Time; Version int64 }
  type SessionClient struct { ClientID string; FirstAt time.Time }
  type CreateInput struct { UserID ids.UserID; ACR string; AMR []string; AuthTime time.Time; DeviceID ids.DeviceID; Guest bool; ClientID string; Risk int; IP netip.Addr; UserAgent string }
  func (m *Module) Create(ctx context.Context, in CreateInput) (Session, secret.String, error) // token for the cookie
  func (m *Module) Validate(ctx context.Context, token secret.String) (Session, error)          // unauthenticated when invalid; slides idle
  func (m *Module) Peek(ctx context.Context, token secret.String) (Session, error)              // validate without sliding (prompt=none checks)
  func (m *Module) Elevate(ctx context.Context, id ids.SessionID, acr string, amr []string, authTime time.Time) (Session, error)
  func (m *Module) AddClient(ctx context.Context, id ids.SessionID, clientID string) error // idempotent
  func (m *Module) Get(ctx context.Context, id ids.SessionID) (Session, error)
  func (m *Module) ListForUser(ctx context.Context, user ids.UserID, p page.Request) ([]Session, string, error)
  func (m *Module) Revoke(ctx context.Context, id ids.SessionID, reason string) error
  func (m *Module) RevokeAll(ctx context.Context, user ids.UserID, reason string, except ids.SessionID) (int, error)
  func (m *Module) CookieName() string // "__Host-portun_sid"
  func (m *Module) Run(ctx context.Context) error // consumes evt.identity.user_deleted / user_status_changed (suspended, locked, deprovisioned → RevokeAll) and evt.session.ended for cache
  ```
  Outbox events: `evt.session.created`, `evt.session.ended` (session ID, user,
  clients, reason) — consumed by oauth (T1.6c) to revoke families.
- **Behaviors:** ADR-0011 in full (registry + Valkey hot state, fail closed,
  30 s revocation cache, timeout computation from settings, client spec and
  `session.policy` objects, encrypted IP and user agent, sign-out
  everywhere). Reasons: `user_logout`, `user_revoked`, `admin_revoked`,
  `user_status`, `user_deleted`, `rp_logout`, `idle` (not written: idle
  expiry is implicit), `security`.
- **Settings:** `session.idle_timeout_seconds` (1800; 60–86400; strictest,
  lower is stricter, bounded), `session.absolute_timeout_seconds` (43200;
  300–2592000; same).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/users/{user_id}/sessions` | `listUserSessions` | management.sessions.read | none |
  | DELETE `/sessions/{session_id}` | `revokeSession` | management.sessions.write | `session.revoked` |
  | POST `/users/{user_id}/sessions:revoke-all` | `revokeUserSessions` | management.sessions.write (reason required) | `session.revoked_all` |

  Account API: GET `/v1/me/sessions` `listMySessions`
  (account.sessions.read, none; marks `current` from the token's `sid`),
  DELETE `/v1/me/sessions/{session_id}` `revokeMySession`
  (account.sessions.write, `session.revoked`), POST `/v1/me/sessions:revoke-all`
  `revokeMySessions` (account.sessions.write, `session.revoked_all`; body
  `{keep_current: bool}`).
  **Resources:** Session `{id, user_id, created_at, auth_time, acr, amr, last_seen_at, idle_expires_at, absolute_expires_at, device_id, guest, clients[{client_id, first_at}], current?}`.
- **Tests:** idle sliding and absolute expiry with synctest, strictest
  timeout resolution table (env, app, policy CEL), Valkey loss → invalid
  (fail closed), revocation visible to another module instance within the
  cache window and immediately on the event, sign out everywhere, user
  suspension revokes all, guest sessions, isolation, reconciliation.
  `// Covers: SESS-01, SESS-02`.
- **Acceptance:** gates pass; `Validate` p99 < 2 ms in a benchmark with
  Valkey in a container (reported).

### T1.4b — BFF token handler

- **Features:** SESS-10. **Owner:** Backend + Security. **Depends on:**
  T1.0a–e. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/session/bff.go`,
  `internal/modules/session/internal/bff/`.
- **Facade:**
  ```go
  type BFFDeps struct { Auditor *audit.Auditor; Valkey *valkey.Client; Keystore *keystore.Store; Egress *egress.Client; Clients ClientDirectory; Clock func() time.Time; Logger *slog.Logger }
  type ClientDirectory interface { // satisfied by *oauth.Module (T1.6a)
      BFFClient(ctx context.Context, clientID string) (oauth.BFFClientConfig, error)
  }
  func NewBFF(d BFFDeps) (*BFF, error)
  func (b *BFF) Handler() http.Handler // mounted at /bff/v1/
  ```
  `oauth.BFFClientConfig` (defined by T1.6a): `{ClientID, ClientSecret
  secret.String (BFF credential), Issuer, AuthorizeURL, TokenURL, RedirectURI,
  Scopes []string, Upstreams map[string]string /* name → base URL */,
  AllowedOrigins []string}`.
- **Endpoints** (protocol-style, not OpenAPI; documented in
  `docs/implementation/B1-tasks.md` and the package doc): `GET
  /bff/v1/{client_id}/login?return_to=…` (PKCE, state and nonce in a sealed
  `__Host-portun_bffs` state cookie, 303 to authorize), `GET
  /bff/v1/{client_id}/callback` (code exchange through the token endpoint
  over HTTP, tokens sealed in Valkey, `__Host-portun_bff` cookie, 303 to
  `return_to` which must be a registered origin path), `GET
  /bff/v1/{client_id}/session` (user claims from the ID token, never tokens),
  `POST /bff/v1/{client_id}/logout` (CSRF header; revokes the refresh token,
  calls RP-initiated logout), `ANY /bff/v1/{client_id}/api/{upstream}/{path…}`
  (proxy with the access token, refresh when < 30 s left, strips cookies and
  hop-by-hop headers, 1 MiB request limit, 30 s timeout, response streamed
  with the upstream's status).
- **Behaviors:** ADR-0011 BFF section; CSRF: unsafe methods require header
  `X-Portun-CSRF` equal to a per-session value returned by `/session`; CORS
  only for `AllowedOrigins`, credentials allowed; tokens never appear in
  responses or logs; `bff.login`/`bff.logout` through the spool.
- **Tests:** against an `httptest` fake authorization server (standard OIDC
  behavior) and an upstream echo server: login, callback with wrong state,
  replayed callback, CSRF missing, refresh before expiry, upstream not
  registered (404), egress blocks a private upstream outside tests, cookie
  attributes. Real-AS journeys in T1.10b. `// Covers: SESS-10`.
- **Acceptance:** gates pass; no token in any HTTP response body or header
  to the browser (test inspects every response).

### T1.5a — Flow engine core

- **Features:** DYN-02. **Owner:** Backend + Architect (review).
  **Depends on:** T1.0a–d. **Class:** L.
- **Files owned:** `internal/modules/flow/` except `doc.go`, `events.go` and
  the node files of T1.5b–d (`internal/nodes/login.go`, `mfa.go`,
  `recovery.go`, created here as functions returning `nil`, owned by those
  tasks); `internal/modules/flow/flowtest/`.
- **Facade:**
  ```go
  type Deps struct {
      Config *config.Module; Valkey *valkey.Client; Auditor *audit.Auditor; Messaging Texts
      Users Users; Passwords Passwords; TOTP OTPVerifier; HOTP OTPVerifier; RecoveryCodes RecoveryCodes
      Passkeys Passkeys; EmailOTP EmailOTP; Credentials CredentialLister; Remembered RememberedDevices
      Devices Devices; Sessions Sessions; Consent Consent; Protect Protect
      Clock func() time.Time; Logger *slog.Logger
  } // every port interface is declared in internal/app/ports.go with the provider facade methods named in T1.1a–T1.9a
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error // kinds flow, flow.mfa_policy (schema from T1.5c), settings
  type Purpose string // PurposeLogin, PurposeSignup, PurposeRecovery, PurposeStepUp, PurposeConsent
  type Binding struct { CookieHash []byte; TransactionToken secret.String } // exactly one set
  type StartInput struct {
      Purpose Purpose; FlowName string; ClientID string; AuthorizationRequestID ids.AuthorizationRequestID
      ReturnTo string; Prompt []string; MaxAge *int; ACRValues []string; LoginHint string; UILocales []string
      SessionToken secret.String; Native bool; IP netip.Addr; UserAgent, Country string
  }
  type Completion struct { Type string /* redirect | session */; Location string; SessionToken secret.String }
  type Step struct { TransactionID ids.TransactionID; TransactionToken secret.String; CookieToken secret.String; Descriptor json.RawMessage; Completion *Completion }
  type Submission struct { Step int; Action, Value string; Inputs map[string]json.RawMessage }
  type Outcome struct { Purpose Purpose; UserID ids.UserID; SessionID ids.SessionID; SessionToken secret.String; ACR string; AMR []string; AuthTime time.Time; AuthorizationRequestID ids.AuthorizationRequestID; ConsentedScopes []string; Guest bool }
  func (m *Module) Start(ctx context.Context, in StartInput) (Step, error)
  func (m *Module) Current(ctx context.Context, id ids.TransactionID, b Binding) (Step, error)
  func (m *Module) Submit(ctx context.Context, id ids.TransactionID, b Binding, s Submission) (Step, error)
  func (m *Module) Cancel(ctx context.Context, id ids.TransactionID, b Binding) error
  func (m *Module) Result(ctx context.Context, id ids.TransactionID) (Outcome, error) // once; then the transaction is deleted
  func (m *Module) NodeTypes() []NodeTypeInfo // name, outcomes, config schema (for the designer)
  ```
- **Behaviors:** ADR-0004 in full: graph schema validation (config kind
  validator), compilation into `Compiled` through `config.NewDerived`,
  built-in default flows as embedded YAML in `internal/defaults/` (the files
  are written by T1.5b–d; T1.5a ships `login-default` with nodes `identify`,
  `authenticate.password`, `complete` implemented as engine test doubles in
  `flowtest` only), transaction store in Valkey (sealed, TTL, step counter,
  binding check in constant time), bundle pinning through
  `config.BundleVersion`, CEL routing with `Bundle.Eval` on the pinned
  bundle, variants (deterministic split by SHA-256 of transaction ID modulo
  100), outcome routing, terminal nodes `complete` (creates or elevates the
  session through the `Sessions` port, returns Completion) and `terminate`
  (error screen with the configured error code), core nodes `branch`, `set`
  (writes `vars`), `notify` (Messaging port, template name in config),
  `terminate`, `complete`. Screen text resolved through `Messaging.Text`
  with the transaction's locale (`Negotiate` once at start). Every start and
  submission is recorded through the spool (`flow.transaction_started`,
  `flow.step_submitted` with node, action and outcome; inputs never).
  Transaction limits: 50 steps, 10 failed submissions per node then
  `terminate` with `too_many_attempts`.
- **Errors:** unknown or expired transaction `not_found`; binding mismatch
  `not_found` (indistinguishable); stale step `conflict` (`stale_step`);
  input validation `validation_failed` with pointers `/inputs/<name>`.
- **Tests:** graph validation table (unreachable node, dangling goto,
  missing outcome entry, unknown node type, silent cycle), pinning (publish
  a new flow mid-transaction, the transaction keeps the old graph),
  variants distribution, step replay, binding mismatch, Valkey loss
  (transaction gone → `not_found`), every descriptor emitted validates
  against `screen.schema.json` (helper in `flowtest`), fuzz the flow spec
  validator. `// Covers: DYN-02`.
- **Acceptance:** gates pass; a reviewer can build a new node type from the
  package documentation alone.

### T1.5b — Built-in nodes and default login and sign-up flows

- **Features:** none of its own (supports DYN-02, AUTH-01, AUTH-03, AUTH-05,
  AUTH-06; the features' owners keep them). **Owner:** Backend.
  **Depends on:** T1.5a. **Class:** L.
- **Files owned:** `internal/modules/flow/internal/nodes/login.go` and new
  files `identify.go`, `password.go`, `otp.go`, `passkey.go`, `totp.go`,
  `signup.go`, `verify.go`, `consent.go`, `terms.go`;
  `internal/modules/flow/internal/defaults/login-default.yaml`,
  `signup-default.yaml`, `consent-default.yaml`; matching tests.
- **Nodes** (type → config → outcomes → behavior):
  - `identify` — `{identifiers: [email|username|phone], passkey_autofill: bool,
    allow_signup: bool}` → `success`, `not_found`, `blocked`; looks up the
    user (`Users.FindByIdentifier`), always answers the same screen timing for
    unknown users (no enumeration: `not_found` continues to a password or
    OTP screen unless `allow_signup`), calls `Protect.CheckLogin`, sets
    `user` variables, offers conditional passkey UI.
  - `authenticate.password` — `{}` → `success`, `failure`, `expired`; uses
    `Passwords.Verify` (or `VerifyAbsent`), records `factor.succeeded|failed`,
    `Protect.RecordFailure|Success`; `expired` when the credential is expired
    or `must_change` (routes to `password.change`).
  - `password.change` — `{}` → `success`; new password with policy feedback.
  - `authenticate.otp` — `{channel: email}` → `success`, `failure`; sends
    and verifies email codes (`EmailOTP`).
  - `authenticate.magic_link` — `{cross_device: bool}` → `success`,
    `failure`; `polling` component while waiting.
  - `authenticate.webauthn` — `{discoverable: bool}` → `success`, `failure`.
  - `authenticate.totp` — `{}` → `success`, `failure` (also accepts HOTP).
  - `signup.collect` — `{attributes: [names], identifiers: [types],
    require_password: bool}` → `success`, `conflict`; builds the form from the
    user schema (required attributes first); creates the user and password
    in one transaction (`Users.CreateUserTx` + `Passwords.SetTx` through
    `Auditor.Change`); `signup.completed`.
  - `verify.identifier` — `{type: email}` → `success`, `failure`; sends a code
    and marks the identifier verified.
  - `consent` — `{}` → `success`, `denied`; uses the `Consent` port
    (`ConsentRequired`, `RecordConsent`), `scope_list` component, skips when
    not required (first party, remembered).
  - `terms.accept` — `{version: string, url: string}` → `success`, `declined`.
- **Default flows:** `login-default` (identify → passkey when the user has
  one, else password; password-less users get email OTP → consent →
  complete), `signup-default` (collect → verify email → consent → complete),
  `consent-default`. T1.5c later inserts the MFA and remember-device nodes
  into `login-default.yaml`; ownership of that file passes to T1.5c when
  T1.5b merges.
- **Tests:** each node's outcomes table with fakes (`authntest`,
  `identitytest` fakes that pass the providers' contract suites), user
  enumeration timing test (statistical: unknown and known users within 10 %
  median), descriptors validate against the schema, sign-up atomicity (user
  without password never committed), full login journey through the engine
  with real modules in an integration test (identity, authn with Valkey,
  session). `// Covers: DYN-02` (journey test), plus `AUTH-01`, `AUTH-03`,
  `AUTH-05`, `AUTH-06` on the node tests.
- **Acceptance:** gates pass; the default login works for password, email
  OTP, magic link and passkey users in the integration test.

### T1.5c — MFA policies, step-up and remember device

- **Features:** AUTH-17, AUTH-19, AUTH-20. **Owner:** Backend + Security.
  **Depends on:** T1.5b. **Class:** L.
- **Files owned:** `internal/modules/flow/internal/nodes/mfa.go`,
  `stepup.go`, `remember.go`, `internal/modules/flow/internal/policy/`,
  `internal/modules/flow/internal/defaults/login-default.yaml` (after T1.5b),
  `step-up-default.yaml`, `internal/modules/flow/stepup.go` (facade
  additions below).
- **MFA policies (AUTH-20):** config kind `flow.mfa_policy` (§3.2). The
  `mfa.check` node evaluates all published policies whose CEL `condition`
  matches (app, org — empty until B3 —, risk, user, request) in `priority`
  order and merges them strictest-wins: `required` OR, `allowed_factors`
  intersection, `phishing_resistant_only` OR, `enrollment_grace_seconds` min.
  Outcomes: `satisfied` (session or this transaction already has an allowed
  factor), `challenge`, `enroll` (no allowed factor enrolled and grace
  expired), `grace` (no factor, grace running: continue and remind). Nodes
  `mfa.challenge` (offers the user's enrolled allowed factors: webauthn, totp,
  hotp, email OTP, recovery code) and `mfa.enroll` (TOTP with confirmation,
  passkey, recovery codes shown once after the first factor). The
  administration environment's platform default policy requires
  `phishing_resistant_only` (ADR-0030).
- **ACR and AMR mapping:** `amr` values per RFC 8176 (`pwd`, `otp`, `hwk`,
  `swk`, `user`, `pin`, `mfa`, `sms` unused, `email` (non-RFC, documented));
  `acr` values `urn:portun:acr:pwd` (single factor), `urn:portun:acr:mfa`
  (two factors), `urn:portun:acr:phr` (phishing-resistant: a user-verified
  passkey), and NIST mappings `urn:portun:acr:aal1|aal2|aal3` advertised in
  discovery `acr_values_supported`; ordering phr > mfa > pwd.
- **Step-up (AUTH-17):** `acr_values` and `max_age` on authorize start a
  login flow that, with a valid session of lower `acr` or older `auth_time`,
  runs `step-up-default` (challenge only, no identify) and calls
  `Sessions.Elevate`; `stepup.succeeded|failed`. RFC 9470 challenges from
  APIs use `apimw.StepUpRequired` (written by T1.0c, used by the Account
  API); this task documents the end-to-end behavior for customers' APIs and
  tests that a 401 challenge followed by authorize with the requested
  `acr_values`/`max_age` yields a token that satisfies it.
- **Remember device (AUTH-19):** node `remember.offer` (checkbox on the MFA
  screen when `flow.remember_device.window_seconds` > 0 and the policy does
  not forbid it) and check in `mfa.check`: a valid `__Host-portun_rmd` cookie
  for this user and device (`RememberedDevices.Check`) satisfies the MFA
  requirement unless the policy is `phishing_resistant_only` or the request
  asks for a higher `acr`; the AMR then contains the
  first factor's method only (no second-factor `amr` is claimed), and the
  `acr` is `urn:portun:acr:pwd` with the MFA policy counted as satisfied;
  `urn:portun:acr:mfa` is issued only when a second factor was used in this
  transaction. Users manage
  remembered devices through the Account API device list (T1.1b removes the
  device; authn deletes its remembered entries on `evt.identity.device_removed`).
- **Settings:** `flow.remember_device.window_seconds` (0 = off;
  0–7,776,000; strictest, lower is stricter, bounded), registered by the flow
  module; `RememberedDevices` (authn) takes the window as an argument.
- **Facade additions:** `type MFAPolicy struct { Required,
  PhishingResistantOnly bool; AllowedFactors []string;
  EnrollmentGraceSeconds int; MatchedPolicies []string }` and `func (m
  *Module) EffectiveMFAPolicy(ctx context.Context, clientID string, user
  ids.UserID) (MFAPolicy, error)` (for the console and tests).
- **authn addition (owned here):** `internal/modules/authn/remembered.go`,
  `internal/modules/authn/internal/remember/`:
  ```go
  type RememberedDevices struct{ /* … */ }
  type RememberDeps struct { DB *db.DB; Auditor *audit.Auditor; Clock func() time.Time; Logger *slog.Logger }
  func NewRememberedDevices(d RememberDeps) (*RememberedDevices, error)
  func (r *RememberedDevices) Remember(ctx context.Context, user ids.UserID, device ids.DeviceID, window time.Duration) (secret.String, error)
  func (r *RememberedDevices) Check(ctx context.Context, user ids.UserID, device ids.DeviceID, token secret.String) (bool, error)
  func (r *RememberedDevices) ForgetDevice(ctx context.Context, user ids.UserID, device ids.DeviceID) error
  func (r *RememberedDevices) Run(ctx context.Context) error // evt.identity.device_removed, user_deleted
  ```
- **Tests:** policy merge table (conditions over app and risk, phishing
  resistant only rejects TOTP), grace period with synctest, enrollment
  journey, step-up from `pwd` to `mfa` and to `phr`, `max_age` forcing
  re-authentication, RFC 9470 header format, remembered device satisfies
  MFA within window and not after, not for `phr`, cookie of another user
  rejected. `// Covers: AUTH-17, AUTH-19, AUTH-20`.
- **Acceptance:** gates pass.

### T1.5d — Recovery journeys and guest sessions

- **Features:** AUTH-08, AUTH-23. **Owner:** Backend. **Depends on:**
  T1.5b. **Class:** L.
- **Files owned:** `internal/modules/flow/internal/nodes/recovery.go`,
  `guest.go`, `internal/modules/flow/internal/defaults/recovery-default.yaml`,
  `internal/modules/flow/recovery.go` (facade additions),
  `internal/api/management/recovery.go`, `internal/api/apitest/fixtures_recovery.go`.
- **Recovery (AUTH-08):** default flow `recovery-default`: identify →
  choose method (`flow.recovery.methods`: `email_link`, `email_otp`,
  `recovery_code`) → verify → `password.change` and/or `mfa.enroll` →
  revoke other sessions (`Sessions.RevokeAll`, reason `security`) →
  notify (`notify` node, template `authn.recovery_completed`) → complete;
  `recovery.completed`. Recovery codes (T1.2b) redeemable as a recovery
  method. Admin-assisted recovery: facade
  ```go
  func (m *Module) IssueRecoveryLink(ctx context.Context, user ids.UserID, ttl time.Duration) (Challenge, error) // magic link that starts recovery-default bound to the user
  ```
  and Management operation:

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | POST `/users/{user_id}/recovery:issue-link` | `issueRecoveryLink` | management.credentials.write (reason required) | `recovery.link_issued_by_admin` |

  (also used by `resetUserPassword` mode `send_link`, T1.2a, through the
  Management handler's `Recovery` port). Recovery never reveals whether an identifier exists
  (same screens and timing).
- **Guest sessions (AUTH-23):** node `guest.start` (creates a guest user
  through `Users.CreateUser{Guest: true, Status: active}` with no
  identifiers and a session with `Guest: true`, `acr` empty), enabled by
  `flow.guest.enabled` (false) per environment and application; guest TTL
  `flow.guest.ttl_seconds` (2,592,000); node `guest.upgrade` (inside
  `signup-default` when the session is a guest: `Users.UpgradeGuestTx`, sets
  password, `Sessions.Elevate`, `guest.upgraded`) keeping the user ID so
  carts and trials survive; expired guests are deprovisioned by a worker
  (`func (m *Module) RunGuestReaper(ctx context.Context) error`, daily,
  through `Users.Transition` to `deprovisioned`, then erasure after 30 days).
- **Tests:** recovery by each method, attempts limits, enumeration-safe
  timing, sessions revoked after recovery, admin link single-use and expiry,
  guest creation, upgrade keeps the user ID and session, reaper with synctest.
  `// Covers: AUTH-08, AUTH-23`.
- **Acceptance:** gates pass.

### T1.6a — OAuth/OIDC core

- **Features:** FED-01, OAUTH-01, OAUTH-05. **Owner:** Backend + Security.
  **Depends on:** T1.0a–e. **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/oauth/` except `doc.go`, `events.go`,
  `migrations.go` and the files of T1.6b–g (`internal/clientauth/`,
  `internal/grant/clientcredentials.go`, `internal/grant/refresh.go`,
  `internal/token/opaque.go`, `internal/endpoint/{userinfo,introspect,revoke,logout}.go`,
  `internal/consent/`, `internal/resource/`, `internal/native/`, created
  here as interfaces or registration functions and owned by those tasks);
  `internal/modules/oauth/oauthtest/`; `internal/modules/oauth/internal/jose/`;
  `internal/api/management/applications.go`;
  `internal/api/apitest/fixtures_applications.go`.
- **Package layout** (fixed so T1.6b–g plug in without touching core files):
  `internal/endpoint/` (HTTP handlers: `authorize.go`, `token.go`,
  `discovery.go`, `jwks.go`, plus T1.6d/e files), `internal/grant/`
  (`registry.go`: `type Handler interface { GrantType() string; Handle(ctx
  context.Context, c *ClientContext, r *TokenRequest) (*TokenResponse, error)
  }`; `authorizationcode.go` here), `internal/clientauth/` (`type
  Authenticator interface { Method() string; Authenticate(ctx, r
  *http.Request, form url.Values) (*ClientContext, error) }`, with
  `none` here; T1.6b adds the others), `internal/token/` (`Minter` for ID and
  access tokens, JWT format here; opaque format by T1.6d through `type
  Format interface`), `internal/client/` (the `oauth.client` kind, bundle
  index by client ID through `config.NewDerived`, secrets table repository
  stub used by T1.6b).
- **Facade:**
  ```go
  type Deps struct {
      DB *db.DB; Auditor *audit.Auditor; Config *config.Module; Valkey *valkey.Client; Keystore *keystore.Store
      Signer Signer; Flow FlowStarter; Sessions SessionReader; Users UserReader
      Egress *egress.Client; Issuer func(ctx context.Context) (string, error) // https://<request host>
      Clock func() time.Time; Logger *slog.Logger
  }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error // kinds oauth.client, oauth.api_resource (T1.6f schema), settings
  func (m *Module) Handler() http.Handler // /.well-known/openid-configuration, /.well-known/oauth-authorization-server, /oauth2/authorize, /oauth2/authorize/resume, /oauth2/token, /jwks, plus T1.6d/e endpoints
  type ApplicationType string // AppWeb, AppSPA, AppNative, AppService
  type Application struct { /* every field of the Application resource below */ }
  type ApplicationInput struct { /* create fields */ }
  type IssuedSecret struct { ID ids.ClientSecretID; Secret secret.String; Hint string; CreatedAt time.Time; ExpiresAt *time.Time }
  func (m *Module) CreateApplication(ctx context.Context, in ApplicationInput) (Application, *IssuedSecret, error)
  func (m *Module) GetApplication(ctx context.Context, id ids.ApplicationID) (Application, error)
  func (m *Module) ListApplications(ctx context.Context, p page.Request) ([]Application, string, error)
  func (m *Module) UpdateApplication(ctx context.Context, id ids.ApplicationID, expectedVersion int64, patch json.RawMessage) (Application, error) // merge patch
  func (m *Module) DeleteApplication(ctx context.Context, id ids.ApplicationID, expectedVersion int64) error // archive + revoke secrets, grants, families
  func (m *Module) BFFClient(ctx context.Context, clientID string) (BFFClientConfig, error)
  func (m *Module) VerifyAccessToken(ctx context.Context, token, audience string) (AccessToken, error) // JWT or opaque; used by apimw (T1.8a)
  type AccessToken struct { Subject, ClientID, SessionID, ACR string; AMR, Scopes []string; AuthTime, ExpiresAt time.Time; ActorType string /* user | service */ }
  ```
- **Endpoints and protocol rules:**
  - `/oauth2/authorize` (GET, POST): OAuth 2.1 §4.1 and OIDC Core §3.1.
    `response_type=code` only (`unsupported_response_type` otherwise; implicit
    and hybrid disabled, settings `oauth.legacy.*` locked false in B1);
    `client_id` must be an active published client; `redirect_uri` exact
    string match against the registered list (native loopback rule in
    T1.6g; when only one URI is registered it may be omitted); PKCE
    required, `code_challenge_method=S256` only (`invalid_request`
    otherwise); `state` passed through; `nonce` optional (code flow) and
    echoed in the ID token when present; `scope` ⊆ client `allowed_scopes` ∪
    `openid profile email offline_access` (unknown scopes `invalid_scope`);
    `response_mode` `query` (default) or `form_post` (HTML auto-submit page
    with CSP nonce, OIDC Form Post); `prompt` `none|login|consent` (`create`
    starts sign-up); `max_age`, `acr_values`, `login_hint`, `ui_locales`,
    `id_token_hint` (verified with `Signer`, mismatched user →
    `login_required` with prompt=none), `resource` (T1.6f), `request` and
    `request_uri` rejected with `request_not_supported` /
    `request_uri_not_supported`. Errors before the client and redirect URI
    are validated are shown on an error page (hosted UI route
    `/login/error?code=…`), never redirected; afterwards redirected with
    `error`, `error_description`, `state` and `iss` (RFC 9207).
  - Session handling: a valid session (`Sessions.Peek`) satisfying
    `max_age`, `acr_values` and consent with `prompt` ≠ `login|consent`
    issues a code immediately (SSO across the tenant's apps, FED-01);
    `prompt=none` without that → `login_required`, `consent_required` or
    `interaction_required`. Otherwise the request is stored as
    `areq:<azr id>` and `Flow.Start` is called with the purpose and the
    request ID; the browser gets 303 to `/login/?txn=<id>` with the
    transaction cookie.
  - `/oauth2/authorize/resume?azr=…` (GET): `Flow.Result`, sets the session
    cookie, `Sessions.AddClient`, issues the code (`prt_ac_…`, 60 s, record
    per §3.3), redirects; `code.issued`.
  - `/oauth2/token` grant `authorization_code`: client authentication through
    the registered `Authenticator` for the client's method (`none` for
    public clients here; T1.6b adds the others), code `GETDEL`, tombstone,
    reuse → revoke the family issued for that code (T1.6c revocation helper)
    and `invalid_grant`; PKCE S256 verification in constant time;
    `redirect_uri` must match when it was sent at authorize; tokens per
    ADR-0025; response `{access_token, token_type: "Bearer", expires_in,
    scope, id_token?, refresh_token?}` with `Cache-Control: no-store`;
    `token.issued` (types, client, audience, `jti`; never the token).
    Errors per RFC 6749 §5.2 (`invalid_request`, `invalid_client` with 401 and
    `WWW-Authenticate` for Basic, `invalid_grant`, `unauthorized_client`,
    `unsupported_grant_type`, `invalid_scope`, `invalid_target`).
  - ID token per ADR-0025; claims for scopes `profile` (`name`,
    `given_name`, `family_name`, `preferred_username`, `locale`,
    `updated_at` from user attributes of the same names), `email`
    (`email`, `email_verified` from the primary email identifier).
  - Discovery documents (OIDC Discovery 1.0 §3, RFC 8414 §2), identical
    content at both well-known URLs: `issuer`, `authorization_endpoint`,
    `token_endpoint`, `userinfo_endpoint`, `jwks_uri`,
    `end_session_endpoint`, `introspection_endpoint`, `revocation_endpoint`,
    `scopes_supported`, `response_types_supported: ["code"]`,
    `response_modes_supported: ["query","form_post"]`,
    `grant_types_supported`, `subject_types_supported: ["public"]`,
    `id_token_signing_alg_values_supported`, `token_endpoint_auth_methods_supported`,
    `token_endpoint_auth_signing_alg_values_supported`,
    `code_challenge_methods_supported: ["S256"]`, `claims_supported`,
    `acr_values_supported`, `ui_locales_supported`,
    `authorization_response_iss_parameter_supported: true`,
    `request_parameter_supported: false`, `request_uri_parameter_supported: false`,
    `require_pushed_authorization_requests: false`,
    `tls_client_certificate_bound_access_tokens: false`; `Cache-Control:
    public, max-age=300`. Issuer = `https://<host>` (the request host
    resolved to the environment; one issuer per host).
  - `/jwks`: `Signer.JWKS`.
  - Application management through `config.ApplyTx` (kind `oauth.client`,
    object name = client ID) plus secrets in the same transaction (T1.6b
    provides `issueSecretTx`; until it merges, confidential clients cannot be
    created and return `validation_failed` `auth_method_unavailable`).
- **Application resource** (`oauth.client` spec and API body):
  `{id, name, type (web|spa|native|service), status (active|disabled),
  first_party, redirect_uris[], post_logout_redirect_uris[],
  allowed_origins[], grant_types[], token_endpoint_auth_method
  (none|client_secret_basic|client_secret_post|private_key_jwt|tls_client_auth|self_signed_tls_client_auth),
  jwks?, jwks_uri?, tls_client_auth_subject_dn?, allowed_scopes[],
  allowed_resources[], default_resource?, id_token_signed_response_alg,
  id_token_ttl_seconds, refresh {enabled, sliding_ttl_seconds,
  absolute_ttl_seconds, bound_to_session}, session {idle_timeout_seconds?,
  absolute_timeout_seconds?}, consent {required, remember}, flows {login?,
  signup?, recovery?, step_up?}, bff {enabled, upstreams[{name,
  base_url}]}, attestation? (T1.6g), quota? {tokens_per_hour} (T1.6b),
  created_at, updated_at, version}` plus, in the create response only,
  `client_secret`. Rules (validator): `web` and `service` are confidential;
  `spa` and `native` use `none` unless `bff.enabled` (BFF credential is a
  secret held by Portun); `service` has only `client_credentials`; redirect
  URIs absolute, no fragments, `https` except native loopback and private-use
  schemes (T1.6g); wildcards forbidden.
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/applications` | `listApplications` | management.applications.read | none |
  | POST `/applications` | `createApplication` | management.applications.write | `application.created` (companions `config.draft_saved`, `config.bundle_published`, `client_secret.created`) |
  | GET `/applications/{application_id}` | `getApplication` | management.applications.read | none |
  | PATCH `/applications/{application_id}` | `updateApplication` | management.applications.write (If-Match) | `application.updated` (companions as above without secret) |
  | DELETE `/applications/{application_id}` | `deleteApplication` | management.applications.write (reason required) | `application.deleted` (companions `config.object_archived`, `config.bundle_published`, `client_secret.revoked`, `grant.revoked`, `refresh_family.revoked`) |
- **Tests:** authorize parameter validation table (every rule above,
  including mix-up `iss`, open redirect attempts, PKCE plain/missing/wrong),
  code single use and reuse revocation, prompt handling, SSO across two
  clients with one session, `form_post` page, discovery content against a
  golden file, ID token claims and signature, issuer per host, isolation
  (a client of tenant A used on tenant B's host is `invalid_client`), fuzz
  the authorize parameter parser and the token request parser.
  `// Covers: FED-01, OAUTH-01, OAUTH-05`.
- **Acceptance:** gates pass; the OpenID conformance tests for the Basic OP
  profile that cover authorize and token (T1.10b) have their prerequisites
  here.

### T1.6b — Client authentication, client credentials and service accounts

- **Features:** OAUTH-02, M2M-01. **Owner:** Security. **Depends on:** T1.6a.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/oauth/internal/clientauth/` (all but
  `none.go`), `internal/grant/clientcredentials.go`,
  `internal/modules/oauth/secrets.go`, `internal/modules/oauth/internal/secret/`,
  `internal/api/management/application_secrets.go`,
  `internal/api/apitest/fixtures_secrets.go`.
- **Behaviors:** `client_secret_basic` (RFC 6749 §2.3.1, form-urlencoded
  decoding of the user and password parts), `client_secret_post`; secrets
  are `prt_cs_…` (ADR-0025), stored as HMAC-SHA256 under the environment key
  `oauth/secrets/<environment TypeID>` (`envelope.DEK.MAC`), compared in
  constant time; at most two active
  secrets per client (rotation overlap), optional expiry; `private_key_jwt`
  (RFC 7523 §3, ADR-0025 rules, `jwks` or `jwks_uri` via egress, replay
  cache); `tls_client_auth` (RFC 8705 §2.1: the certificate's subject DN
  equals `tls_client_auth_subject_dn`, chain verified against
  `PORTUN_MTLS_CA_FILE`) and `self_signed_tls_client_auth` (§2.2: the
  certificate's public key matches a key in the client's JWKS); the client
  certificate comes from the TLS connection or, behind a proxy, from the
  header named by `PORTUN_MTLS_CERT_HEADER` (URL-encoded PEM) only when the
  peer address is in `PORTUN_TRUSTED_PROXIES`; failures
  `client.authentication_failed` (S) and `invalid_client`. Grant
  `client_credentials` (RFC 6749 §4.4) for `service` clients only: scopes ⊆
  `allowed_scopes`, audience from `resource` (T1.6f) or `default_resource`,
  no refresh token, `sub` = client ID, `ActorType` service; quota
  `quota.tokens_per_hour` enforced with `ratelimit` (key per client): 429,
  `Retry-After`, body `{"error":"temporarily_unavailable","error_description":"Token quota exceeded."}`.
  Service accounts (M2M-01) are applications of type `service`; the console
  lists them by filter `type eq "service"`.
- **Facade:**
  ```go
  func (m *Module) CreateSecret(ctx context.Context, app ids.ApplicationID, expiresAt *time.Time) (IssuedSecret, error)
  func (m *Module) ListSecrets(ctx context.Context, app ids.ApplicationID) ([]SecretInfo, error)
  func (m *Module) RevokeSecret(ctx context.Context, app ids.ApplicationID, id ids.ClientSecretID) error
  type SecretInfo struct { ID ids.ClientSecretID; Hint string; CreatedAt time.Time; ExpiresAt, RevokedAt *time.Time }
  ```
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/applications/{application_id}/secrets` | `listApplicationSecrets` | management.applications.read | none |
  | POST `/applications/{application_id}/secrets` | `createApplicationSecret` | management.applications.secrets | `client_secret.created` |
  | DELETE `/applications/{application_id}/secrets/{secret_id}` | `revokeApplicationSecret` | management.applications.secrets | `client_secret.revoked` |
- **Tests:** each method's success and failure table (wrong secret, expired
  secret, revoked secret, assertion replay, wrong `aud`, `alg: none`, HS256
  with the public key as secret, `jku` header, expired assertion, DN
  mismatch, untrusted proxy header ignored), quota with synctest, scope
  restriction, fuzz assertion parsing. `// Covers: OAUTH-02, M2M-01`.
- **Acceptance:** gates pass.

### T1.6c — Refresh tokens

- **Features:** OAUTH-03. **Owner:** Security. **Depends on:** T1.6a.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/oauth/internal/grant/refresh.go`,
  `internal/modules/oauth/internal/refresh/`, `internal/modules/oauth/refresh.go`.
- **Behaviors:** refresh tokens `prt_rt_…`, SHA-256 stored in
  `oauth.refresh_tokens`, family in `oauth.refresh_families`; issued when the
  client's `refresh.enabled` and (`offline_access` granted or
  `bound_to_session`); every use rotates (new token, old row `rotated_at`),
  under `SELECT … FOR UPDATE` of the token row; presenting a rotated or
  revoked token revokes the whole family (`reuse_detected`,
  `refresh_family.revoked`, security notification through the
  `evt.oauth.refresh_reuse_detected` event consumed by T1.9a) and answers
  `invalid_grant`; sliding expiry `sliding_ttl_seconds` (default 1,209,600)
  and absolute family expiry (default 7,776,000); session-bound families are
  revoked on `evt.session.ended` (consumer in this task) and fail if the
  session is gone; `offline` families survive logout but not user
  suspension or deletion (`evt.identity.user_status_changed`,
  `user_deleted`); scope narrowing on refresh allowed (subset), widening
  `invalid_scope`; the new access token keeps `acr`, `amr`, `auth_time` of the
  family; client must match; `refresh_token.issued`, `refresh_token.rotated`.
- **Facade:**
  ```go
  func (m *Module) RevokeFamiliesForSession(ctx context.Context, session ids.SessionID, reason string) (int, error)
  func (m *Module) RevokeFamiliesForUser(ctx context.Context, user ids.UserID, clientID string /* "" = all */, reason string) (int, error)
  func (m *Module) RunRefreshConsumers(ctx context.Context) error
  ```
- **Tests:** rotation, reuse detection (also concurrent double use: exactly
  one succeeds, the family is revoked), sliding and absolute expiry with
  synctest, session end revokes, offline survives logout, scope narrowing,
  cross-client use, isolation, reconciliation. `// Covers: OAUTH-03`.
- **Acceptance:** gates pass; concurrent test run 100 times with `-race`.

### T1.6d — Token formats, userinfo, introspection and revocation

- **Features:** OAUTH-06. **Owner:** Security. **Depends on:** T1.6a.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/oauth/internal/token/opaque.go`,
  `internal/modules/oauth/internal/endpoint/userinfo.go`, `introspect.go`,
  `revoke.go`, their tests.
- **Behaviors:** API resource chooses `jwt` (RFC 9068, ADR-0025) or `opaque`
  (Valkey `at:` record sealed, TTL = lifetime); `VerifyAccessToken` handles
  both and checks the JWT deny list; `/userinfo` (GET and POST, OIDC Core
  §5.3): bearer access token with `openid` and audience the issuer's userinfo
  resource, claims by scope, `WWW-Authenticate` errors per RFC 6750
  (`invalid_token`, `insufficient_scope`), `userinfo.read` (S);
  `/oauth2/introspect` (RFC 7662): authenticated client; a client may
  introspect tokens issued to it, and a client listed in an API resource's
  `introspection_clients` may introspect tokens for that resource; inactive
  answer is exactly `{"active": false}`; active answer `active, scope,
  client_id, sub, exp, iat, nbf, aud, iss, jti, token_type, acr, auth_time`;
  `token.introspected` (S); `/oauth2/revoke` (RFC 7009): authenticated
  client, `token_type_hint` respected but not trusted, refresh tokens revoke
  the family, opaque access tokens deleted, JWT access tokens denied by
  `jti` until `exp`; always 200 for unknown tokens; `token.revoked` (S).
- **Tests:** format switch per resource, opaque lookup after Valkey loss
  (inactive), introspection authorization matrix, revocation of each kind,
  userinfo scopes, error headers, fuzz bearer header parsing.
  `// Covers: OAUTH-06`.
- **Acceptance:** gates pass.

### T1.6e — Consent and RP-initiated logout

- **Features:** OAUTH-07. **Owner:** Backend. **Depends on:** T1.6a.
  **Class:** L.
- **Files owned:** `internal/modules/oauth/internal/consent/`,
  `internal/modules/oauth/consent.go`, `internal/modules/oauth/internal/endpoint/logout.go`,
  `internal/api/management/grants.go`, `internal/api/account/grants.go`,
  `internal/api/apitest/fixtures_grants.go`.
- **Facade:**
  ```go
  type ScopeInfo struct { Value, Description, Resource string }
  type ConsentQuery struct { UserID ids.UserID; ClientID string; Scopes, Resources []string; Prompt bool }
  type ConsentDecision struct { Required bool; Missing []ScopeInfo; FirstParty bool }
  func (m *Module) ConsentRequired(ctx context.Context, q ConsentQuery) (ConsentDecision, error)
  func (m *Module) RecordConsent(ctx context.Context, user ids.UserID, clientID string, scopes, resources []string) error
  type Grant struct { ID ids.GrantID; ClientID, ClientName string; Scopes, Resources []string; CreatedAt, UpdatedAt time.Time; ExpiresAt *time.Time; Version int64 }
  func (m *Module) ListGrants(ctx context.Context, user ids.UserID) ([]Grant, error)
  func (m *Module) RevokeGrant(ctx context.Context, user ids.UserID, id ids.GrantID) error            // + revoke the client's families for the user
  func (m *Module) RemoveGrantScopes(ctx context.Context, user ids.UserID, id ids.GrantID, expectedVersion int64, scopes []string) (Grant, error)
  ```
- **Behaviors:** consent required unless first party with
  `consent.required=false`, or a live grant covers every requested scope and
  resource and `prompt` ≠ `consent`; `remember=false` clients ask every time
  (no grant stored); `offline_access` always needs consent for third-party
  clients; scope descriptions from API resources (T1.6f) localized through
  messaging keys `scope.<resource>.<scope>`; per-scope revoke narrows the
  grant and revokes refresh families whose scopes are no longer covered.
  RP-initiated logout (OIDC RP-Initiated Logout 1.0) at `/logout` (GET,
  POST): `id_token_hint` (signature verified, expired accepted), `client_id`,
  `post_logout_redirect_uri` (exact match against the client's list, else
  no redirect), `state`, `ui_locales`; without a valid hint the user
  confirms on the hosted page `/login/logout` (CSRF-protected POST back);
  ends the session (`Sessions.Revoke`, reason `rp_logout`), clears the
  cookie, redirects with `state` or shows the signed-out page;
  `logout.completed` (S).
- **Operations:**

  | Method and path | operationId | Permission | Audit event |
  |-----------------|-------------|-----------|-------------|
  | GET `/users/{user_id}/grants` | `listUserGrants` | management.grants.read | none |
  | PATCH `/users/{user_id}/grants/{grant_id}` | `updateUserGrant` | management.grants.write (If-Match) | `grant.updated` |
  | DELETE `/users/{user_id}/grants/{grant_id}` | `revokeUserGrant` | management.grants.write | `grant.revoked` |

  Account API: GET `/v1/me/grants` `listMyGrants` (account.grants.read,
  none), PATCH `/v1/me/grants/{grant_id}` `updateMyGrant`
  (account.grants.write, `grant.updated`), DELETE `/v1/me/grants/{grant_id}`
  `revokeMyGrant` (account.grants.write, `grant.revoked`).
  **Resources:** Grant `{id, client_id, client_name, scopes, resources, created_at, updated_at, expires_at, version}`;
  UpdateGrant (merge patch) `{remove_scopes: [..]}`.
- **Tests:** consent decision table, remembered consent, prompt=consent,
  first-party skip, per-scope revoke effect on refresh, logout with and
  without hint, open-redirect attempts, `state` echo. `// Covers: OAUTH-07`.
- **Acceptance:** gates pass.

### T1.6f — API registry and resource indicators

- **Features:** OAUTH-04. **Owner:** Backend. **Depends on:** T1.6a.
  **Class:** L.
- **Files owned:** `internal/modules/oauth/internal/resource/`,
  `internal/modules/oauth/apis.go`, `internal/api/management/apis.go`,
  `internal/api/apitest/fixtures_apis.go`.
- **Kind `oauth.api_resource`:** `{identifier (absolute URI, no fragment),
  name, scopes [{value (^[a-z][a-z0-9_.:-]{0,127}$), description,
  consent_required (true)}], access_token_format (jwt|opaque),
  access_token_ttl_seconds, signing_alg, allow_offline_access,
  introspection_clients [], allowed_clients [] (empty = any client whose
  allowed_resources lists it)}`. Built-in resources per environment:
  userinfo (`<issuer>/userinfo`, scopes `openid profile email
  offline_access`), the Account API (`<issuer>/v1/me`, scopes
  `account.*`).
- **Behaviors:** RFC 8707: `resource` parameter at authorize (one or more)
  and at the token endpoint (selects the audience of this access token,
  must be ⊆ the resources granted, else `invalid_target`); without
  `resource` the client's `default_resource`; scope values are interpreted
  per resource (`scope` must belong to one of the requested resources or to
  OIDC); audience `aud` = resource identifier; per-resource format, TTL and
  algorithm.
- **Facade:**
  ```go
  type APIResource struct { ID ids.ConfigObjectID; Identifier, Name string; Scopes []ScopeInfo; AccessTokenFormat string; AccessTokenTTLSeconds int; SigningAlg string; AllowOfflineAccess bool; IntrospectionClients, AllowedClients []string; Version int64 }
  func (m *Module) CreateAPIResource(ctx context.Context, in APIResource) (APIResource, error)
  func (m *Module) GetAPIResource(ctx context.Context, id ids.ConfigObjectID) (APIResource, error)
  func (m *Module) ListAPIResources(ctx context.Context, p page.Request) ([]APIResource, string, error)
  func (m *Module) UpdateAPIResource(ctx context.Context, id ids.ConfigObjectID, expectedVersion int64, patch json.RawMessage) (APIResource, error)
  func (m *Module) DeleteAPIResource(ctx context.Context, id ids.ConfigObjectID, expectedVersion int64) error
  ```
- **Operations:** GET/POST `/apis` (`listApis`, `createApi`), GET/PATCH/DELETE
  `/apis/{api_id}` (`getApi`, `updateApi`, `deleteApi`); permissions
  `management.apis.read|write`; audit `api_resource.created|updated|deleted`
  (companions `config.draft_saved`, `config.bundle_published`,
  `config.object_archived`). **Resources:** APIResource as the kind plus
  `{id, created_at, updated_at, version}`.
- **Tests:** resource selection table, `invalid_target`, multiple resources
  at authorize and one per token request, per-resource TTL and format,
  identifier uniqueness, built-in resources present. `// Covers: OAUTH-04`.
- **Acceptance:** gates pass.

### T1.6g — Native apps and app attestation

- **Features:** OAUTH-18. **Owner:** Security. **Depends on:** T1.6a.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/oauth/internal/native/`.
- **Behaviors:** RFC 8252: redirect URIs of native clients may be
  private-use schemes in reverse-domain form (must contain a dot, §7.1),
  claimed `https` URIs (§7.2) or loopback `http://127.0.0.1:{port}/…` and
  `http://[::1]:{port}/…` where any port matches at authorize (§7.3);
  `localhost` rejected (§8.3); no client secret; PKCE mandatory (already
  global); embedded user agents are not detectable server-side and are
  documented as unsupported. App attestation (client `attestation`:
  `{policy: off|optional|required, android: {package_name,
  certificate_sha256: [..], decryption_key, verification_key,
  require_device_integrity: MEETS_DEVICE_INTEGRITY|MEETS_STRONG_INTEGRITY},
  ios: {team_id, bundle_id, environment: production|development}}`):
  - iOS App Attest: `POST /oauth2/native/app-attest/challenge` (returns a
    one-time challenge in Valkey, 300 s), `POST /oauth2/native/app-attest/register`
    (attestation object verification: CBOR `fmt: apple-appattest`, x5c chain
    to the Apple App Attestation Root CA pinned in code, nonce =
    SHA-256(authData ‖ SHA-256(challenge)), RP ID hash = SHA-256(team_id +
    "." + bundle_id), counter 0, AAGUID `appattest` or `appattestdevelop`
    per environment; stores the key in `oauth.app_attest_keys`,
    `app_attest_key.registered`); token requests of such clients carry
    header `Portun-App-Attest: <key id>.<base64url assertion>` over
    SHA-256(code_verifier) (counter must increase, signature with the stored
    key).
  - Android Play Integrity: token requests carry header
    `Portun-Play-Integrity: <integrity token>`; decrypted locally (JWE
    `A256KW` + `A256GCM` with the app's decryption key, then JWS `ES256`
    verified with the app's verification key, both from the Play Console,
    stored in the client spec as secret references through
    `keystore`-wrapped values); checks `requestDetails.requestHash` =
    base64(SHA-256(code_verifier)), `requestPackageName`, `appIntegrity`
    (`PLAY_RECOGNIZED`, package and certificate digests), device verdict per
    policy, timestamp within 60 s.
  - `required` policy without valid evidence → `invalid_client`
    (`attestation_failed`); `optional` records the verdict in the access
    token claim `att` (`ios`|`android`|`none`).
  **S2 — security approval needed:** JWE key wrapping `A256KW` (AES key wrap,
  NIST SP 800-38F) is not in the B0 approved list; it is used only to read
  Play Integrity tokens, through go-jose, in this package.
- **Tests:** redirect URI matching table (ports, schemes, localhost), App
  Attest verification with a test CA and generated attestation objects
  (valid, wrong nonce, wrong RP ID, wrong root, counter replay), Play
  Integrity tokens built with test keys (valid, wrong hash, wrong package,
  stale), policy modes, fuzz CBOR attestation parsing. `// Covers: OAUTH-18`.
- **Acceptance:** gates pass; class L (no live Apple or Google service is
  called: verification is local by design).

### T1.7a — Headless Authentication API

- **Features:** UX-03. **Owner:** Backend. **Depends on:** T1.5a. **Class:** L.
- **Files owned:** `internal/api/auth/` (handlers; server construction from
  T1.0c stays), its tests.
- **Operations** (`/v1/auth`, permission `public`):

  | Method and path | operationId | Audit event |
  |-----------------|-------------|-------------|
  | POST `/v1/auth/flows/{purpose}/transactions` | `startTransaction` | `flow.transaction_started` |
  | GET `/v1/auth/transactions/{transaction_id}` | `getTransaction` | none |
  | POST `/v1/auth/transactions/{transaction_id}/steps` | `submitStep` | `flow.step_submitted` |
  | POST `/v1/auth/transactions/{transaction_id}:cancel` | `cancelTransaction` | `flow.step_submitted` |
  | POST `/v1/auth/magic-links:redeem` | `redeemMagicLink` | `flow.step_submitted` |

  **Resources:** StartTransaction `{client_id, return_to?, login_hint?,
  ui_locales?, native?}` (for browser journeys started by
  `/oauth2/authorize` the transaction already exists); Step = the ADR-0004
  descriptor plus `completion?`; SubmitStep `{step, action, value?,
  inputs}`; RedeemMagicLink `{token}` (the hosted page reads the token from
  the URL fragment so it never reaches server logs).
- **Behaviors:** browser binding through `__Host-portun_txn` (HttpOnly,
  Secure, SameSite=Lax) set on start; native binding through the
  `transaction_token` returned once in the start response
  (`Authorization: Transaction …` afterwards); CORS for custom UIs from the
  client's `allowed_origins` only (credentials allowed, preflight cached 600
  s); CSRF: cookie-bound requests must carry the `httpx.CSRF` header;
  completion of type `session` (native, custom UIs without OAuth) returns
  the session token once in the body only when the request is
  token-bound, otherwise sets the session cookie. Rate limiting class
  `auth_api` (T1.9b) is applied in wiring.
- **Tests:** every operation with fixtures for a scripted test flow
  (`flowtest`), binding mismatch, CORS allow and deny, CSRF, native token
  path, responses validate against the OpenAPI document (kin-openapi).
  `// Covers: UX-03`.
- **Acceptance:** gates pass.

### T1.7b — Hosted-login renderer

- **Features:** DYN-04. **Owner:** Frontend. **Depends on:** T1.0c.
  **Class:** L.
- **Files owned:** `web/` (new: `package.json`, `pnpm-workspace.yaml`,
  `pnpm-lock.yaml`, `web/login/**`, `web/e2e/**` skeleton with the
  Playwright config used by T1.10b), `internal/api/hostedui/` (Go package
  embedding `dist/`, serving `/login/` with ADR-0019 headers), `Makefile`
  targets `web-tools`, `web-lint`, `web-test`, `web-build`, `web-check`,
  `e2e` and their addition to `GATES` (`web-lint web-test web-check`),
  `.github/workflows` steps for them (pinned action SHAs).
- **Work:** ADR-0019 in full; one Lit component per descriptor component
  type; `portun-flow` reads `txn` from the query string, loads the screen,
  submits steps, follows completions, shows messages; WebAuthn through
  `navigator.credentials.create/get` with the JSON options from the
  descriptor (base64url conversion), conditional mediation on the identify
  screen; TOTP enrollment draws the QR code from the `otpauth` URI with a
  small QR encoder written in TypeScript in `web/login/src/qr/` (byte mode,
  error correction M, versions 1–10, verified against test vectors from
  ISO/IEC 18004 examples and decoding by the browser's `BarcodeDetector`
  where available); magic-link landing `/login/magic#token=…`; logout
  confirmation page `/login/logout`; error page `/login/error`; RTL layout
  from `dir`.
- **Tests:** Vitest unit tests per component (render from fixture
  descriptors generated from `screen.schema.json` examples, events), a
  schema-conformance test that every component type in the schema has a
  renderer, the QR encoder test vectors, axe checks in component tests,
  bundle-size budget (≤ 60 KiB gzip for the entry). End-to-end journeys are
  T1.10b. `// Covers: DYN-04` in the Vitest suite names (the traceability
  tool reads `Covers:` from test file headers).
- **Acceptance:** `make web-lint web-test web-build web-check` pass; the Go
  gates pass with the embedded build; CSP of ADR-0019 sent and no CSP
  violation in a smoke test page load (Playwright, T1.10b).

### T1.8a — Administrator sign-in and token authentication of the APIs

- **Features:** none of its own (approved plan item 4; ADR-0030).
  **Owner:** Backend + Security. **Depends on:** T1.0a–c. **Class:** L.
- **Files owned:** `internal/modules/tenancy/` (migration `00002_admin_environment.sql`
  adding `administration` to the environment kind CHECK and a partial unique
  index of one administration environment per tenant; `CreateTenant` creates
  it; `DeleteEnvironment` refuses it; tests), `internal/api/apimw/token.go`
  (`TokenAuthenticator`), `scope.go` (`ScopeAuthorizer`), their tests,
  `internal/api/adminrealm/` (new: provisioning of built-in clients and API
  resources and the initial-admin invitation; reconciler worker),
  `api/openapi/platform/openapi.yaml` (`initial_admin_email` on
  `createTenant`, `initial_admin` status in the response; new operation
  below), `internal/api/platformgen` (regenerated), `internal/api/platform`
  (handler changes), `internal/app/portun/bootstrap.go` (`migrate
  --bootstrap-operator <email>`), `internal/api/apitest/fixtures_platform_b1.go`.
- **API:**
  ```go
  type TokenVerifier interface { // satisfied by *oauth.Module
      VerifyAccessToken(ctx context.Context, token, audience string) (oauth.AccessToken, error)
  }
  type TokenAuthConfig struct { Audience func(r *http.Request) (string, error); Realm func(ctx context.Context) (ids.EnvironmentID, error); BreakGlass AuthConfig }
  func NewTokenAuthenticator(v TokenVerifier, cfg TokenAuthConfig, emit func(context.Context, audit.Emitted) error) (*TokenAuthenticator, error)
  func (a *TokenAuthenticator) Middleware() httpx.Middleware
  type ScopeAuthorizer struct{}
  func (ScopeAuthorizer) Allowed(ctx context.Context, actor scope.Actor, permission string) bool
  ```
  The actor carries the granted scopes (new field `Scopes []string` on
  `scope.Actor`, added by this task; `json:"-"` so it never reaches audit
  records).
- **Behaviors:** ADR-0030 in full: the token's issuer must be the tenant's
  administration environment (Management API) or the operator tenant's
  (Platform API); the environment in a Management path is checked as in B0;
  scope wildcards; break-glass token only on the Platform API, recorded
  `platform.break_glass_used`; failures 401 with `WWW-Authenticate: Bearer
  error="invalid_token"`; insufficient scope 403 `permission_denied` with
  `WWW-Authenticate: Bearer error="insufficient_scope", scope="<permission>"`.
- **Operations:** Platform API `createTenant` gains `initial_admin_email`
  (optional; response `initial_admin: {email_masked, status:
  invited|pending}`); new `POST /platform/v1/tenants/{tenant_id}:invite-admin`
  `inviteTenantAdmin` (platform.tenants.write, `user.created` on the tenant
  chain, companion `magic_link.sent`).
- **Tests:** tenancy migration and administration environment rules, token
  authenticator table (wrong issuer, other tenant's admin token, wrong
  audience, expired, revoked `jti`, missing scope, wildcard scope,
  break-glass off and on), provisioning idempotency, reconciler retries a
  failed invitation, B0 matrices still pass with tokens (the harness gains a
  token-minting helper using `signingtest`). No feature IDs; `// Covers:
  SEC-09, TEN-01` (B0 features whose behavior changes).
- **Acceptance:** gates pass; the bootstrap token works only on the
  Platform API and only when configured.

### T1.9a — Brute-force and stuffing protection, security notifications

- **Features:** SEC-01, SEC-06. **Owner:** Security. **Depends on:** T1.0a–d.
  **Class:** L. Strict coverage.
- **Files owned:** `internal/modules/protect/` except `doc.go`, `events.go`;
  `internal/modules/protect/protecttest/`; `internal/platform/ipasn/` (new:
  IP-to-ASN lookup from an iptoasn.com TSV file, public-domain data
  (PDDL), path `PORTUN_IPASN_FILE`, optional; without it ASN limits are off
  and a startup log line says so).
- **Facade:**
  ```go
  type Deps struct { Valkey *valkey.Client; Config *config.Module; Auditor *audit.Auditor; Users UserLocker; Mail Mailer; ASN *ipasn.DB; Clock func() time.Time; Logger *slog.Logger }
  type UserLocker interface { TransitionTx(ctx context.Context, tx *audit.Tx, id ids.UserID, to identity.Status, lockedUntil *time.Time) (identity.User, error) }
  func New(d Deps) (*Module, error)
  func RegisterConfig(r *config.Registry) error
  type Attempt struct { UserID ids.UserID; IdentifierDigest string; IP netip.Addr; DeviceID ids.DeviceID }
  type Verdict struct { Allowed bool; Delay, RetryAfter time.Duration; Reason string /* user_locked | ip_throttled | asn_throttled | device_throttled */ }
  func (m *Module) CheckLogin(ctx context.Context, a Attempt) (Verdict, error)
  func (m *Module) RecordFailure(ctx context.Context, a Attempt) (Verdict, error)
  func (m *Module) RecordSuccess(ctx context.Context, a Attempt) error
  func (m *Module) Run(ctx context.Context) error // consumes evt.identity.device_registered, evt.oauth.refresh_reuse_detected, evt.flow.recovery_completed → notifications
  ```
- **Behaviors:** counters per user, identifier digest (for unknown users),
  IP (/32 and /64 for IPv6), ASN and device with `ScriptCounterWithLock`;
  progressive delay schedule (`protect.login.delays_ms`, default
  `[0,0,0,500,1000,2000,4000,8000]` indexed by failures, served by the flow
  node as a wait before answering, never by sleeping a goroutine past the
  request deadline); lockout after `protect.login.user_threshold` (5)
  failures within `protect.login.window_seconds` (900) for
  `protect.login.lockout_seconds` (900) or until an admin unlocks
  (`protect.login.lockout_mode`: `temporary|admin`), applied through
  `UserLocker.TransitionTx` (`user.status_changed`) and `protect.locked_out`
  (S); IP/ASN/device thresholds (50/500/20 per window) throttle with
  `Retry-After` and CAPTCHA hook left for B6 (SEC-03); a success resets the
  user counter only. Notifications (SEC-06): new device (template
  `protect.new_device`), refresh-token reuse, recovery completed, lockout —
  to the user's primary verified email, and to the environment's
  `protect.notify.admin_emails` for lockouts and reuse; each
  `security.notification_sent` (S); per-user notification rate limit 10 per
  hour.
- **Settings:** the keys above plus `protect.notify.new_device` (true),
  `protect.notify.admin_emails` (`[]`, union, additive).
- **Tests:** thresholds and windows with synctest, distributed counting
  across two module instances (shared Valkey), lockout and auto-unlock,
  admin mode, ASN file parsing (fuzz), notifications rendered and sent to
  Mailpit, no enumeration through different verdicts for unknown users.
  `// Covers: SEC-01, SEC-06`.
- **Acceptance:** gates pass.

### T1.9b — Rate limiting

- **Features:** SEC-02. **Owner:** Backend. **Depends on:** T1.0a, T1.0d.
  **Class:** L.
- **Files owned:** `internal/platform/ratelimit/` (new),
  `internal/modules/protect/ratepolicy.go` (`RatePolicy` resolver, the only
  protect file this task owns).
- **API:**
  ```go
  type Limit struct { Rate int; Period time.Duration; Burst int }
  type Result struct { Allowed bool; Remaining int; RetryAfter, ResetAfter time.Duration }
  func New(c *valkey.Client, clock func() time.Time) *Limiter
  func (l *Limiter) Allow(ctx context.Context, k valkey.Key, lim Limit, cost int) (Result, error)
  type Policy func(r *http.Request) (k valkey.Key, lim Limit, policyName string, ok bool)
  func Middleware(l *Limiter, p Policy, failOpen bool, logger *slog.Logger) httpx.Middleware
  // protect:
  func (m *Module) RatePolicy(class string) ratelimit.Policy // classes: authorize, token, auth_api, management, account, introspect, userinfo, bff
  ```
- **Behaviors:** GCRA through `ScriptGCRA`; headers per
  draft-ietf-httpapi-ratelimit-headers (`RateLimit-Policy: "<name>";q=<rate>;w=<seconds>`,
  `RateLimit: "<name>";r=<remaining>;t=<reset seconds>`); 429 problem
  `rate_limited` with `Retry-After` (OAuth endpoints answer in OAuth error
  format); keys per tenant + class + client ID (token, introspect) or + IP
  (authorize, auth_api) or + actor (management, account); limits from
  settings `protect.rate.<class>_per_second` (defaults token 200,
  authorize 50, auth_api 50, management 50, account 20, introspect 500,
  userinfo 200, bff 100; merge ceiling, bounded; burst = 2 × rate); fail
  closed for `token` and `auth_api`, fail open (logged, metric
  `portun_ratelimit_unavailable_total`) for others.
- **Tests:** GCRA conformance (steady rate, burst, cost > 1), header
  formats, per-tenant independence, fail-open/closed with Valkey stopped,
  middleware integration with `httptest`. `// Covers: SEC-02`.
- **Acceptance:** gates pass.

## 6. Integration, verification and review

### T1.10a — Wiring, composition and the login scenario

- **Owner:** Backend + DevOps. **Depends on:** G1–G3. **Class:** L.
- **Files owned:** `internal/app/portun/` (all), `cmd/portun`,
  `deploy/compose/` (environment variables for new modules),
  `docs/implementation/LOCAL-DEVELOPMENT.md`, removal of every
  `UnimplementedHandler` embedding and every `Pending` fixture,
  `internal/api/apimw` (`ErrNotImplemented` mapping removed).
- **Work:** migrations in order (`outbox`, `keys`, `audit`, `api`,
  `tenancy`, `config`, `identity`, `authn`, `signing`, `session`, `oauth`);
  one audit registry with every module's events (duplicate names fail
  startup); one config registry with every kind and setting; module
  construction with real facades in the ports (compile-time interface
  assertions in a `wiring_test.go`); routes `/.well-known/*`, `/oauth2/*`,
  `/jwks`, `/userinfo`, `/logout`, `/login/*`, `/bff/v1/*`, `/v1/auth/*`,
  `/v1/me*`, `/v1/*`, `/platform/v1/*`, each with the rate-limit class of
  T1.9b and `httpx` security headers; workers (signing rotation, sessions,
  refresh consumers, groups recompute, messaging dispatcher, protect
  notifications, credential cleanup, guest reaper, admin-realm reconciler);
  Valkey and egress configuration (`PORTUN_VALKEY_*`, `PORTUN_EGRESS_*`,
  `PORTUN_SMTP_*`, `PORTUN_MTLS_*`, `PORTUN_IPASN_FILE`,
  `PORTUN_AUTHN_BREACHED_FILTER`) documented in the package doc;
  readiness checks (Valkey, SMTP reachability is not a readiness condition).
- **Scenario test** (`TestServeLogin`, integration): provision a tenant with
  an initial admin, admin signs in to the administration environment with a
  passkey (virtual WebAuthn through the library's test helpers), creates an
  application and a user through the Management API with a token, the user
  signs in through authorize → hosted Auth API steps → code → tokens,
  refresh, userinfo, introspection, logout; audit chains verify; zero
  unaudited rows; no goroutine leak at shutdown.
- **Acceptance:** gates pass; no pending fixture and no unimplemented
  operation remains (T1.10a deletes the `Pending` field, so a pending fixture
  no longer compiles).

### T1.10b — End-to-end journeys, OpenID conformance and benchmarks

- **Owner:** QA + Test. **Depends on:** T1.10a. **Class:** L (E where noted).
- **Files owned:** `web/e2e/**`, `test/conformance/oidc/**`,
  `test/bench/**`, Makefile targets `test-e2e`, `test-conformance`, `bench`.
- **Work:** Playwright journeys (Chromium, ADR-0019) against `portun serve`
  with Compose dependencies: password login, sign-up with email
  verification (Mailpit), email OTP, magic link same-device and
  cross-device, passkey registration and login with virtual authenticators
  (and conditional UI), TOTP enrollment and MFA, step-up via `acr_values`,
  remember device, recovery by email link and by recovery code, guest
  upgrade, consent and revocation, RP-initiated logout, BFF SPA login and
  API proxy, lockout and notification email, RTL locale screenshot check;
  axe checks on every screen (zero violations). OpenID conformance: run the
  OpenID Foundation conformance suite (Basic OP, Config OP, Form Post OP
  profiles) in a container if its image can be pulled; otherwise implement
  `test/conformance/oidc` as Go tests that reproduce the suite's Basic and
  Config OP test modules (named after them, with the same assertions) and
  record that the official suite run is pending. Benchmarks: token endpoint
  (`authorization_code`, `refresh_token`, `client_credentials`) with a
  10 % regression gate against the committed baseline; `/oauth2/authorize`
  with SSO session; `Passwords.Verify`.
- **Acceptance:** journeys green three runs in a row; conformance result
  recorded (suite or own tests); benchmark baseline committed.

### T1.10c — Matrices for the new APIs, protocol isolation, fuzz campaign

- **Owner:** Test. **Depends on:** T1.10a. **Class:** L.
- **Files owned:** `internal/api/apitest/` (harness extension for the
  Authentication and Account APIs: user tokens, transaction bindings;
  fixtures for every Account and Authentication API operation),
  `test/isolation/protocol_test.go`.
- **Work:** add the Auth and Account documents to `apitest.Operations()`;
  the isolation matrix for the Account API (a token of tenant A on tenant
  B's host → 401; another user's resource → 404); the audit-coverage matrix
  for every operation; protocol isolation tests (every OAuth endpoint with a
  client, code, token or session of another tenant or environment fails);
  a 10-minute fuzz campaign per fuzz target added in B1 with crashers
  committed to `testdata/fuzz/`.
- **Acceptance:** all matrices pass for every B1 operation; fuzz report in
  the tracker.

### T1.11 — Reviews, security reviews and corrections

- **Owner:** independent reviewers (fresh agents) + the implementing
  specialists. **Depends on:** T1.10b, T1.10c (task-level reviews start
  as each task merges).
- **Work:** per [00 §6](00-implementation-plan.md#6-review-and-correction-cycle):
  an independent code review of every task, a security review of every
  strict-coverage package (authn, signing, session, oauth, protect, valkey,
  egress, envelope, apimw token auth), threat models per module written
  before the review and checked by it, findings with severity, correction
  briefs to the original agents, up to three cycles, escalation to the
  owner after that; final B1 increment report with traceability.
- **Acceptance:** no open critical or high finding; every B1 feature
  verified to its class in `TRACEABILITY.md` from executed results.

## 7. Items that need the owner

| ID | Item | Where | Default if not answered |
|----|------|-------|-------------------------|
| D1 | Credentials in schema `authn` instead of `identity.*` (Deviation) | ADR-0031 | Work proceeds as proposed; moving the tables later is a schema migration |
| D2 | Signing keys in `signing.keys` instead of `keys.signing_keys` (Deviation) | ADR-0031 | As D1 |
| S1 | SHA-1 for TOTP/HOTP HMAC and the breached-password range API (Deviation from the B0 approved-algorithm list) | ADR-0012 | T1.2a/T1.2b build the SHA-1 paths behind the two named functions; if declined, they are removed before T1.11 and TOTP is SHA-256 only |
| S2 | JWE `A256KW` to read Play Integrity tokens | T1.6g | Built; removed if declined (Android attestation then needs Google's online decode API, class X) |
| A1 | Administrators in a per-tenant `administration` environment; operators in an operator tenant | ADR-0030 | Built as proposed |
| O1 | Organization-level MFA and session policies (AUTH-20, SESS-01) evaluate an `org` variable that stays empty until organizations exist (B3); the B3 organization tasks must add tests for org-scoped policies | T1.4a, T1.5c | Recorded here so it is not lost |
| O2 | The 40+ locale catalogs are content (UX-26, B4); B1 ships the engine with six locales and two pseudo-locales | T1.2e | As stated |

## Coverage table

Every B1 feature of the requirement map, with the one task that owns it.
Checked by script (report in the tracker).

| Feature | Task |
|---------|------|
| AUTH-01 | T1.2a |
| AUTH-02 | T1.2a |
| AUTH-03 | T1.2c |
| AUTH-05 | T1.2d |
| AUTH-06 | T1.2b |
| AUTH-08 | T1.5d |
| AUTH-17 | T1.5c |
| AUTH-19 | T1.5c |
| AUTH-20 | T1.5c |
| AUTH-23 | T1.5d |
| DYN-02 | T1.5a |
| DYN-04 | T1.7b |
| DYN-10 | T1.2e |
| FED-01 | T1.6a |
| IDM-01 | T1.1a |
| IDM-02 | T1.1a |
| IDM-03 | T1.1b |
| IDM-05 | T1.1a |
| IDM-12 | T1.1a |
| IDM-14 | T1.1b |
| M2M-01 | T1.6b |
| OAUTH-01 | T1.6a |
| OAUTH-02 | T1.6b |
| OAUTH-03 | T1.6c |
| OAUTH-04 | T1.6f |
| OAUTH-05 | T1.6a |
| OAUTH-06 | T1.6d |
| OAUTH-07 | T1.6e |
| OAUTH-18 | T1.6g |
| SEC-01 | T1.9a |
| SEC-02 | T1.9b |
| SEC-06 | T1.9a |
| SESS-01 | T1.4a |
| SESS-02 | T1.4a |
| SESS-04 | T1.3 |
| SESS-10 | T1.4b |
| UX-03 | T1.7a |
