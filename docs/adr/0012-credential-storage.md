# ADR-0012: Credential storage, password hashing and one-time-password algorithms

- Status: proposed (item S1 needs the owner's approval)
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (AUTH-01, AUTH-02, AUTH-03, AUTH-06, AUTH-08, [03 §1.4–1.5](../plan/03-standards-and-compliance.md#14-other-identity-standards), [08 §3.8](../plan/08-engineering-standards.md#38-security-rules), ADR-0006)

## Context
Credentials must resist offline attack if the database leaks, be destroyed by
crypto-shredding when a user or tenant is erased, follow NIST SP 800-63B, and
interoperate with authenticator apps. Plan AUTH-01 requires Argon2id and a
KMS-held pepper.

## Decision

**Storage.** Table `authn.credentials` (ADR-0031 D1): one row per credential
with type `password`, `totp`, `hotp`, `recovery_codes` or `webauthn`. Secret
material (`secret` column) is encrypted with AES-256-GCM under the **user's
data key** (`keystore.SubjectKey(tenant, "user/<user TypeID>")`), associated
data `"portun.authn.v1/<tenant>/<credential TypeID>"`. Erasing the user shreds
the key and therefore every credential, including in backups.

**Passwords (AUTH-01).**
- Preparation: PRECIS OpaqueString profile (RFC 8265 §4.2,
  `golang.org/x/text/secure/precis` v0.44.0), length counted in code points;
  limits from settings (default minimum 12, maximum 128; NIST minimum 8 and at
  least 64 allowed).
- Pepper: an environment data key (`keystore.SubjectKey(tenant,
  "authn/pepper/<environment TypeID>")`); `prehash = HMAC-SHA256(HKDF(DEK,
  "portun.authn.pepper.v1"), prepared password)` through the new
  `envelope.DEK.MAC` (task T1.0a). The pepper never leaves the key store
  unwrapped except in process memory.
- Hash: Argon2id (`golang.org/x/crypto/argon2` v0.58.0) over `prehash`,
  16-byte random salt, 32-byte output, PHC string
  `$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>`. Parameters are the platform
  setting `authn.password.argon2` (policy `locked`, floor m=19456 KiB, t=2,
  p=1, OWASP). A process-wide semaphore (`PORTUN_AUTHN_HASH_CONCURRENCY`,
  default `GOMAXPROCS`) bounds memory. On successful login with outdated
  parameters the hash is replaced (rehash on login, audited
  `authn.password_rehashed`).
- Comparison in constant time (`crypto.Equal`); a login for an unknown user
  still runs one Argon2id hash with a dummy salt (no user-enumeration timing).
- Policies (settings, merge strictest): minimum and maximum length, character
  classes (default none, NIST), history count (default 0), expiry days
  (default 0 = never), breached check mode (`offline` default, `online`,
  `off` only below platform floor if the platform allows).
- History: `authn.password_history` keeps the last N hashes (encrypted like
  credentials) to reject reuse.

**Breached passwords (AUTH-02).**
- Offline: a binary fuse filter (own implementation, 8-bit fingerprints,
  false-positive rate ≈ 0.4 %) over SHA-1 digests of breached passwords,
  loaded from `PORTUN_AUTHN_BREACHED_FILTER` (file built by
  `portunctl breached build` from the HIBP "Pwned Passwords" text format), plus
  a built-in filter of the 100,000 most common passwords from SecLists
  (MIT license, attribution in `NOTICE`).
- Online (class X): k-anonymity range query `GET
  https://api.pwnedpasswords.com/range/<first 5 hex of SHA-1>` with
  `Add-Padding: true`, through `platform/egress`, 2 s timeout, result cached
  in Valkey for 24 hours per prefix; on failure fall back to offline.

**TOTP and HOTP (AUTH-06).** RFC 6238 / RFC 4226; 160-bit random seed; default
6 digits, 30 s period, ±1 step window, algorithm HMAC-SHA1 (selectable SHA256,
SHA512 per tenant); last used time step stored to prevent reuse within the
window; HOTP counter resynchronization window 10. Verified against the RFC 4226
Appendix D and RFC 6238 Appendix B test vectors.

**Recovery codes (AUTH-08).** 10 codes of 10 characters from the Crockford
base32 alphabet (50 bits each), shown once; stored as HMAC-SHA256 under the
pepper; each usable once; regenerating replaces the set.

**Email OTP and magic links (AUTH-03).** Codes: 6–10 digits (default 6) from
`crypto/rand` without modulo bias; magic links: opaque `prt_ml_…` tokens
(ADR-0025). Only their HMAC under the pepper is stored, in Valkey, with TTL
(default 600 s for codes, 900 s for links) and an attempt counter (default
5); comparison in constant time; a challenge is bound to its transaction and,
for same-device links, to the transaction cookie.

**S1 — Deviation — owner approval required.** The B0 approved-algorithm list
in `platform/crypto` rejects SHA-1. Two standards used here require it:
HMAC-SHA1 for TOTP/HOTP (RFC 4226/6238; Google Authenticator and most apps
accept only SHA-1) and the SHA-1 prefix of the Pwned Passwords range API.
Neither relies on SHA-1 collision resistance. Proposal: add two narrowly
named functions to `platform/crypto`: `OTPHMAC(alg, key, counter)` (HMAC with
SHA-1, SHA-256 or SHA-512, for RFC 4226/6238 only) and `BreachedRangeDigest(password)`
(SHA-1, for k-anonymity lookups only); `crypto/sha1` stays banned elsewhere by
depguard. Fallback if declined: TOTP with SHA-256 only (incompatible with
several authenticator apps) and the offline corpus keyed by SHA-256 (no online
range API).

## Consequences
- A database leak yields encrypted Argon2id hashes behind a KMS-protected
  pepper; erasure is a key deletion.
- Login latency includes one Argon2id evaluation (≈ 20–40 ms on one core at
  the default parameters, measured by the T1.2a benchmark).
- Imported legacy hashes (IDM-07, later increment) are verified with their
  algorithm once and replaced by Argon2id on the next login.
