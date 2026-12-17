# ADR-0025: Token formats and the JOSE library (decision D-04)

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (D-04, OAUTH-06, [03 §1.1–1.2](../plan/03-standards-and-compliance.md#11-oauth-2x-ietf))

## Context
D-04: the protocol layer is our own implementation on vetted primitives; a
spike decides which JOSE library passes the hardening review. The OpenID
provider issues ID tokens, JWT access tokens (RFC 9068) or opaque access
tokens, refresh tokens, and verifies client assertions (`private_key_jwt`,
RFC 7523). JWT handling is a classic source of vulnerabilities (`alg: none`,
algorithm confusion, `jku`/`x5u` header injection, missing `typ` checks).

## Options considered
1. **Own JWS on the standard library:** smallest surface; we would own
   parsing, JWK handling and RSA-PSS/EdDSA details.
2. **`github.com/go-jose/go-jose/v4` v4.1.9** (Apache-2.0, released
   2026-11-05, in the plan baseline): parse functions require an explicit list
   of accepted algorithms, compact serialization only when asked, JWK and
   thumbprint (RFC 7638) support, opaque signers for KMS signing; widely
   reviewed (used by Kubernetes, Dex, Vault).
3. **`github.com/lestrrat-go/jwx/v3` v3.5.1** (MIT): feature-rich, larger API,
   more automatic behavior (key fetching) that we would have to disable.

## Decision
- **go-jose v4.1.9** for JWS, JWK, JWK thumbprints and JWT claim handling.
  Only `internal/modules/signing` and `internal/modules/oauth/internal/jose`
  import it (depguard). The wrapper:
  - parses with `jose.ParseSigned(token, allowed)` where `allowed` is
    exactly `ES256, PS256, RS256, EdDSA` intersected with what the caller
    accepts; HMAC algorithms and `none` are never accepted;
  - rejects tokens with `jku`, `x5u`, `jwk`, `x5c` or `crit` headers (keys come
    only from registered JWKS or our own key store);
  - requires the expected `typ` (`at+jwt` for access tokens we accept back,
    `JWT` or absent for client assertions as RFC 7523 allows, `logout+jwt` in
    later increments);
  - compact serialization only; JSON serialization is rejected;
  - size limit 16 KiB per token, and a fuzz target (`FuzzParseCompact`) with
    a corpus of truncated, malformed and attack tokens.
- **ID token** (OIDC Core §2): `iss`, `sub`, `aud` (client_id), `exp`,
  `iat`, `auth_time`, `nonce` (when sent), `acr`, `amr`, `azp`, `sid`, plus
  scope-driven claims; `typ` header `JWT`; `kid` header; default lifetime
  3,600 s (client setting `id_token_ttl_seconds`, 300–86,400).
- **JWT access token** (RFC 9068): header `typ: at+jwt`; claims `iss`, `sub`,
  `aud` (API resource identifier, RFC 8707), `exp`, `iat`, `nbf`, `jti`
  (UUIDv7 as TypeID suffix), `client_id`, `scope`, `auth_time`, `acr`, `amr`,
  `sid` (when a session exists); default lifetime 600 s (resource setting
  `access_token_ttl_seconds`, 60–86,400). Permissions in tokens (AUTHZ-17,
  B2) add the claims `roles` and `permissions`, with size limits.
- **Opaque tokens** (access tokens when the API resource chooses `opaque`,
  every refresh token, client secrets, magic links): `prt_<kind>_` followed by
  43 base64url characters (32 random bytes) and `_` plus 6 base64url
  characters of a CRC-32 checksum, so secret scanners can recognise them;
  kinds `at`, `rt`, `cs` (client secret), `ml` (magic link), `ac`
  (authorization code), `bff` (BFF session). Only the SHA-256 of a token is
  stored. Opaque access tokens are looked up in Valkey (ADR-0026).
- **Client assertions** (`private_key_jwt`): `iss` = `sub` = client_id, `aud`
  contains the issuer or the token endpoint URL, `exp` at most 300 s after
  `iat`, `jti` unique (replay cache in Valkey until `exp`); keys from the
  client's registered `jwks` or `jwks_uri` (fetched through
  `platform/egress`, cached 300 s).
- **Introspection** (RFC 7662) answers for opaque and JWT access tokens and
  refresh tokens of the calling client or resource; **revocation** (RFC 7009)
  revokes refresh-token families, opaque access tokens and JWT access tokens
  (by `jti`, kept in a Valkey deny list until `exp`).

## Consequences
- The JOSE surface is one reviewed library behind a narrow wrapper with an
  explicit algorithm allow-list; algorithm confusion and header injection are
  closed by construction and tested.
- If go-jose is ever withdrawn, only the wrapper changes.
