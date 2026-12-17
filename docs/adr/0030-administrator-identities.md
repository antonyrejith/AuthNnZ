# ADR-0030: Administrator identities and Management API authentication

- Status: proposed — fills a gap in the plan; needs the owner's confirmation (item A1)
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([00 §10 item 4](../implementation/00-implementation-plan.md#10-approval-requested), [10 §3](../plan/10-api-standards.md#3-api-families), TEN-23, AUTHZ-27)

## Context
B0 authenticates the Platform and Management APIs with one bootstrap operator
token. B1 (T1.8) must replace it with "admin sign-in through the platform's
own OIDC; machine clients with scopes", scope-based until B2's authorization
engine takes over (approved plan item 4). The plan says that tenant
administrators sign in to the console and Management API (later through their
own company IdP, TEN-23), and that machine clients use client credentials
(`private_key_jwt` recommended). It does not say where administrator accounts
live. They must not be end users of the tenant's own environments (an end user
of Acme's production app is not an Acme administrator), and platform operators
must be separate from every tenant.

## Options considered
1. Administrators as users in the tenant's own environments with a flag:
   mixes end users and staff, and an environment deletion would delete admins.
2. One global administrator directory outside the tenant model: a second
   identity system to build.
3. **An administration environment per tenant**, of kind `administration`,
   created with the tenant, using the same identity, authentication, session,
   flow and OAuth modules as any environment, and never used for the tenant's
   own applications. Platform operators are the administration environment of
   the platform's own operator tenant. Chosen.

## Decision
- **Tenancy:** environment kind `administration` (migration in schema
  `tenancy`, task T1.8a). `CreateTenant` creates it next to the requested
  environments; exactly one per tenant; it cannot be deleted while the tenant
  exists. Its host is `admin.<tenant's first host>` unless another host is
  added. The platform's operator tenant (slug `portun-operators`) is created
  by `portun migrate --bootstrap-operator <email>`.
- **Built-in applications** in each administration environment (published
  `oauth.client` objects with `first_party: true`, created at provisioning):
  `portun-console` (type `spa` with the BFF token handler) and
  `portun-cli` (type `native`). The API resources `https://<admin
  host>/v1` (Management API) and, for the operator tenant,
  `https://<operator host>/platform/v1` (Platform API) are published with one
  scope per permission name used in the OpenAPI documents
  (`management.users.read`, …) plus wildcard scopes ending in `.*`.
- **Initial administrator:** `createTenant` accepts `initial_admin_email`; the
  user is created in the administration environment with status `invited`
  and receives a magic link (AUTH-03) to set a passkey or password.
- **Machine clients:** applications of type `service` in the administration
  environment, authenticated with `private_key_jwt` (recommended),
  `client_secret_basic` or mTLS; their `allowed_scopes` bound what they get.
- **Management API authentication** (replaces the bootstrap token,
  `apimw.TokenAuthenticator`): bearer JWT access tokens (RFC 9068) whose `iss`
  is the issuer of the tenant's administration environment (the tenant comes
  from the host, ADR-0002, and must match), `aud` the Management API
  resource, verified locally against that environment's keys; `sub` becomes
  the actor (`admin` for users, `service` for clients), `scope` the granted
  scopes. Platform API tokens must come from the operator tenant.
- **Scope-based authorization in B1** (`apimw.ScopeAuthorizer`): an operation
  is allowed when the token's scopes contain its `x-required-permission`, or a
  wildcard prefix of it (`management.users.*`, `management.*`). In B1 every
  active administrator may be granted every `management.*` scope; machine
  clients only their allowed scopes. B2 (task T2.21) replaces this with admin
  roles evaluated by the authorization engine (AUTHZ-27).
- **Bootstrap token:** kept only as a break-glass credential, disabled unless
  `PORTUN_API_OPERATOR_TOKEN_SHA256` is set, accepted only on the Platform API,
  every use recorded as `platform.break_glass_used`.
- **Phishing-resistant MFA for administrators** (plan 04 §8.2): the
  administration environment's default MFA policy requires a passkey or
  security key (AUTH-20 `phishing_resistant_only`), locked at platform level.

**A1 — needs the owner's confirmation:** administrators living in a per-tenant
`administration` environment, and platform operators in an operator tenant.

## Consequences
- No second identity system: administrators get passkeys, MFA policies,
  sessions and audit like any user, and TEN-23 (console SSO through the
  customer's IdP, B3) becomes a federation connection on the administration
  environment.
- Every Management API call is attributable to a named administrator or
  machine client.
