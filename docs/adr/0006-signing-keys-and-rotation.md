# ADR-0006: Token signing keys: storage, rotation and JWKS

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([04 §8.1](../plan/04-architecture.md#81-key-hierarchy), SESS-04, D-07)

## Context
Each tenant environment is an OpenID provider with its own issuer and keys
(SESS-04: RS256, PS256, ES256, EdDSA; automatic rotation with JWKS overlap;
emergency rotation in one call). Plan 04 §8.1: signing keys are wrapped by the
tenant KEK; standard tiers decrypt them in memory, high-assurance tiers sign
inside the KMS or HSM. The B0 `kms.KMS` interface signs only with ECDSA P-256.

## Options considered
1. All keys in the KMS: strongest, but the B0 KMS signs only P-256 and every
   token would be a KMS call (latency target `/oauth2/token` p99 < 50 ms,
   50,000 token operations/s per cell).
2. Keys generated in the process, private key encrypted under the tenant KEK
   with `kms.Encrypt`, decrypted into memory on use. Fast; supports every
   approved algorithm.
3. Both, selected per environment by a locked platform setting. Chosen.

## Decision
- **Table `signing.keys`** (module `signing`, see ADR-0031 D2):
  `tenant_id, environment_id, id (kid, key_… TypeID), alg, status, mode,
  public_jwk jsonb, private_ciphertext bytea NULL, kek_ref text NULL,
  kms_key_ref text NULL, created_at, activates_at, deactivates_at,
  unpublishes_at, revoked_at, revoked_reason, version`. Status:
  `next` → `active` → `retiring` → `retired`, or `revoked` from any state.
- **Mode `software`** (default): the private key is generated with
  `crypto/rand` (P-256, Ed25519, RSA 3072), serialized as PKCS#8 and
  encrypted with `kms.Encrypt(tenantKEK, pkcs8, aad)` where `aad =
  "portun.signing.v1/<tenant TypeID>/<environment TypeID>/<kid>"`. Decrypted
  keys are cached in memory per process for at most 10 minutes
  (`PORTUN_SIGNING_KEY_CACHE_TTL`), as `crypto.Signer`, and the cache is
  emptied on revocation events.
- **Mode `kms`** (high-assurance tiers, platform setting
  `signing.mode`, policy `locked`): the key is a KMS signing key
  (`kms.CreateKey(name, kms.PurposeSign)`, name
  `sig_<tenant uuid>_<env uuid>_<n>`); only ES256 is available in this mode
  until the KMS interface adds other algorithms. Signing calls `kms.Sign`;
  the DER signature is converted to the JWS `R‖S` form.
- **One active key per algorithm** per environment. The default algorithm is
  ES256 (`signing.default_alg`); a client may request another approved
  algorithm for ID tokens (`id_token_signed_response_alg`), an API resource
  for access tokens. A key for an algorithm is created on first need.
- **Rotation** (worker, one instance per environment at a time through a
  PostgreSQL advisory lock, every 5 minutes):
  - a `next` key is created `signing.prepublish_seconds` (default 86,400)
    before the active key's `deactivates_at`, so it is in JWKS before it
    signs;
  - at `deactivates_at` (default 90 days after activation,
    `signing.rotation_days`, bounded 1–365), `next` becomes `active` and the
    old key `retiring`;
  - a `retiring` key stays in JWKS until `unpublishes_at = deactivates_at +
    max token lifetime it signed + 300 s skew` and then becomes `retired`.
- **Emergency rotation** (`POST …/signing-keys/{key_id}:revoke`, reason
  required): the key becomes `revoked` and leaves JWKS immediately; if it was
  active, a new key is created and activated in the same transaction; the
  `signing.key_revoked` event empties signing and verification caches. Tokens
  signed by the revoked key fail verification wherever JWKS is refreshed;
  refresh tokens are opaque and stay valid, so clients obtain new tokens
  signed by the new key.
- **JWKS** (`/jwks`): public keys with status `next`, `active` and `retiring`,
  each with `kid`, `alg`, `use: "sig"`, sorted by `kid`; `Cache-Control:
  public, max-age=300`; served from memory, refreshed on the
  `evt.signing.keys_changed` event and every 60 seconds (static stability).
- **Every change** (create, activate, retire, revoke) is an audited write
  (`signing.key_created`, `signing.key_activated`, `signing.key_retired`,
  `signing.key_revoked`; category `key_management`). Private key material
  never appears in records, logs or API responses.
- **Destroying the tenant KEK** (tenant deletion) makes every software key
  unrecoverable (crypto-shredding).

## Consequences
- Token signing is an in-memory operation in the default mode.
- High-assurance tenants get KMS-held keys at the cost of KMS latency and ES256
  only, until the KMS interface grows.
- JWKS consumers that cache for five minutes always see a new key at least a
  day before it signs.
