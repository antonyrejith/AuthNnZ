# ADR-0027: WebAuthn library, passkey policy and authenticator metadata

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (AUTH-05, D-04, [03 §1.4](../plan/03-standards-and-compliance.md#14-other-identity-standards))

## Context
AUTH-05: platform and roaming authenticators, synced and device-bound
passkeys, conditional UI (autofill), attestation policy, FIDO MDS3. WebAuthn
Level 3 verification (CBOR, COSE keys, attestation formats, certificate
chains) is intricate and security-critical; FIDO server certification is a GA
target.

## Options considered
1. Own implementation on the standard library and a CBOR library: full
   control, a large review surface (packed, tpm, android-key,
   android-safetynet, apple, fido-u2f attestation formats).
2. **`github.com/go-webauthn/webauthn` v0.18.2** (BSD-3-Clause, released
   2026-09-19, in the plan baseline): maintained successor of duo-labs/webauthn,
   used by Gitea, Authelia and others; all attestation formats; MDS3 support in
   its `metadata` package. Dependencies (all permissive): fxamacker/cbor v2.9.4
   (MIT), go-webauthn/x v0.3.1 (BSD-3), golang-jwt/jwt v5.3.1 (MIT),
   google/go-tpm v0.9.8 (Apache-2.0), go-viper/mapstructure v2.5.0 (MIT).
   Chosen.

## Decision
- **Library:** go-webauthn v0.18.2, imported only by
  `internal/modules/authn/internal/passkey` (depguard). We call its
  ceremony functions with our own session data (challenge, user handle,
  allowed credentials) kept in the flow transaction, never its default
  session stores.
- **Relying party:** RP ID = the environment setting `authn.webauthn.rp_id`
  (default: the registrable domain of the host the transaction started on;
  must be a registrable suffix of every host that uses it, checked at publish
  and per request). Allowed origins = `https://<host>` of the environment's
  hosts plus the native app origins registered on clients
  (`android:apk-key-hash:…`, iOS associated domains via the RP ID).
- **User handle:** 32 random bytes per user, stored in
  `authn.webauthn_users`, never the user ID or any personal data.
- **Registration policy** (environment settings, merge strictest):
  `user_verification` (`required` default for passwordless, `preferred` for
  second factor), `resident_key` (`preferred`), `attestation`
  (`none` default; `indirect`, `direct`, `enterprise`), `allowed_aaguids`
  (empty = any), `require_metadata` (false), `allow_synced` (true),
  `algorithms` (ES256, EdDSA, RS256, in that order).
- **Credential record:** credential ID (unique per environment), COSE public
  key, AAGUID, sign count, transports, backup eligibility and backup state
  (synced vs device-bound), attestation format and trust path verdict,
  authenticator name from metadata, created and last used time.
- **Sign counter:** a counter that does not increase (and is not zero) marks the
  credential `suspected_clone`, fails the login and records
  `authn.passkey_clone_suspected`.
- **Conditional UI:** the identify screen carries `webauthn_get` with
  `mediation: "conditional"` and an empty allow-list; the renderer calls
  `navigator.credentials.get` with `autocomplete="username webauthn"`.
- **Metadata (MDS3):** the BLOB is not downloaded at runtime. An operator
  installs a verified snapshot (`portunctl authn mds import <file>`, which
  verifies the BLOB JWT against the FIDO root certificate pinned in the
  binary and stores it in `authn.mds_snapshots`). Fetching the BLOB from
  `mds3.fidoalliance.org` is an optional worker job through `platform/egress`
  (class X here: no outbound access in this environment). Tests use a BLOB
  signed by a test root.
- **Tests:** the library's ceremonies with recorded fixtures from Chrome's
  virtual authenticator (packed, none, fido-u2f), fuzzing of
  `clientDataJSON`, `authenticatorData` and attestation objects through our
  wrapper, Playwright virtual authenticators end to end (ADR-0019).

## Consequences
- The attestation surface is a reviewed, maintained library; our code owns
  policy, storage and ceremony state.
- Synced and device-bound passkeys are distinguishable (backup flags), so
  policies such as "device-bound only for admins" are expressible.
