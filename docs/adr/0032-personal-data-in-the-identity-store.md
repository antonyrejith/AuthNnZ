# ADR-0032: Personal data in the identity store: encryption, blind indexes and masked reads

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([00 §3.2](../implementation/00-implementation-plan.md#32-data-design), [13 §1](../plan/13-audit-and-change-tracking.md#1-what-100-audit-covers), IDM-01, IDM-02, IDM-12, SEC-08)

## Context
The plan requires personal data in "encrypted fields with per-subject data
keys wrapped by the tenant key; crypto-shredding on erasure", and every reveal
of masked personal data to be audited. At the same time users must be found by
identifier (login), identifiers and some attributes must be unique, and
admins search users (IDM-12, `email ew "@acme.com"`).

## Options considered
1. Plaintext columns with database encryption at rest: searchable, but no
   crypto-shredding per user and a database dump reveals everything.
2. Everything encrypted, no index: shreddable, but no login by identifier and
   no uniqueness.
3. Encrypted values plus keyed blind indexes for exact matching, and a
   per-attribute classification that decides what is searchable. Chosen.

## Decision
- **Classification.** The user schema (`identity.user_schema` configuration
  object, IDM-01) marks each custom attribute `pii: true|false`,
  `unique: true|false`, `searchable: true|false`. Identifiers (email, phone,
  username, custom IDs) are always personal data.
- **Encryption.** Personal attributes are stored together in
  `identity.users.pii` as AES-256-GCM ciphertext of a JSON object under the
  user's data key (`keystore.SubjectKey(tenant, "user/<user TypeID>")`,
  associated data `"portun.identity.v1/<tenant>/<user TypeID>/pii"`); each
  identifier's display value in `identity.identifiers.value_ciphertext` the
  same way. Non-personal attributes are plain JSON in `identity.users.profile`.
- **Blind indexes.** For lookup and uniqueness, `blind_index =
  HMAC-SHA256(K_env, "<type>\x00<normalized value>")` where `K_env` is derived
  with `envelope.DEK.MAC` from the environment index key
  (`keystore.SubjectKey(tenant, "identity/index/<environment TypeID>")`).
  Normalization: email: Unicode NFC, domain converted with IDNA 2008 ToASCII
  (`golang.org/x/net/idna`, profile `Lookup`) and lower-cased, local part kept
  as given except for case folding when the environment setting
  `identity.email_case_insensitive` is true (default true);
  phone: E.164; username: PRECIS UsernameCaseMapped (RFC 8265 §3.3).
  Emails also get a `domain_index` (blind index of the domain) so that
  `email ew "@acme.com"` and `email.domain eq "acme.com"` are answered
  exactly. Unique personal attributes use `identity.unique_values` with the
  same construction.
- **Search grammar.** Plain attributes support `eq ne co sw ew gt ge lt le pr`
  (SCIM-style, plan 10 §4.3); personal attributes and identifiers support
  only `eq` and `pr`, plus `ew "@<domain>"` for emails. A filter using another
  operator on personal data fails with `validation_failed` naming the
  attribute.
- **Masked reads.** API responses mask personal values by default (email
  `a•••@acme.com`, phone last two digits, other attributes `"••••"`).
  `POST …/users/{user_id}:reveal` returns clear values and records
  `user.pii_revealed` (category `sensitive_read`) through the spool before
  answering. The account API (`/v1/me`) shows a user their own data
  unmasked; that read is recorded too.
- **Erasure** (`DELETE …/users/{user_id}`, reason required): deletes the
  user's rows, shreds the user's data key (`keystore.ShredSubject`) and
  records `user.deleted`; audit records that held encrypted personal values
  become unreadable without breaking the hash chain (ADR-0008).
- **Bulk reads** (`listUsers`, segment member lists) are recorded as
  `user.searched` through the spool with the filter (personal operands
  replaced by their fingerprint).

## Consequences
- Login by identifier is one indexed lookup on `(tenant_id, environment_id,
  type, blind_index)`.
- Substring search on personal data is deliberately impossible; admins search
  by exact identifier, email domain or plain attributes.
- Losing the environment index key would orphan identifier lookups; it is never
  shredded except with the tenant.
