# ADR-0004: Flow engine, graph format and server-driven UI contract

- Status: proposed
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan ([04 §4.2–4.3](../plan/04-architecture.md#42-flow-definition-example), ADR-0003)

## Context
Login, sign-up, recovery, step-up and consent journeys are tenant
configuration (DYN-02). The same journey must work in the hosted login, in
embedded components and in native apps without web views (DYN-04), and a
journey in progress must not break when a new configuration is published
(ADR-0003, bundle pinning).

## Options considered
1. Code-defined journeys with feature flags: simple, not dynamic.
2. BPMN or a general workflow engine: far more than needed, heavy runtime.
3. A small directed graph of typed nodes with CEL conditions, compiled into a
   state machine at publish time, returning screen descriptors. Chosen (plan
   04 §4.2).

## Decision

**Storage.** A flow is a configuration object of kind `flow`; its name is the
flow's identifier (`login-default`). Built-in default flows (`login-default`,
`signup-default`, `recovery-default`, `step-up-default`, `consent-default`)
are compiled into the binary and used when the environment has no published
object of that name.

**Graph format** (JSON Schema 2020-12, `api/schemas/flow/flow.schema.json`,
written by T1.0c):

```yaml
kind: flow            # implied by the configuration kind
spec:
  purpose: login      # login | signup | recovery | step_up | consent
  start: identify
  variants:           # optional A/B split; weights sum to 100
    - { flow: login-passkey-first, weight: 20 }
  nodes:
    identify:
      type: identify
      config: { identifiers: [email, username], passkey_autofill: true }
      next:
        - { on: success, when: "user.exists && user.passkeys > 0", goto: passkey }
        - { on: success, goto: password }
        - { on: not_found, goto: signup_offer }
    password: { type: authenticate.password, next: [{ on: success, goto: mfa_check }] }
    …
```

- `nodes` map node IDs (`^[a-z][a-z0-9_]{0,63}$`) to `{type, config, next}`.
- `next` is an ordered list of `{on?, when?, goto}`; `on` matches the node's
  outcome (default `success`), `when` is a CEL boolean expression; the first
  matching entry wins. A node whose outcome matches no entry ends the
  transaction with `flow_misconfigured` (and validation rejects a graph where
  that is statically possible for declared outcomes).
- CEL variables (declared as config CEL fields at `/nodes/*/next/*/when`, all of
  type map): `user` (`exists`, `id`, `status`, `passkeys`, `totp`,
  `recovery_codes`, `email_verified`, `groups`, `attributes`), `app`
  (`client_id`, `first_party`, `requires_mfa`), `session` (`exists`, `acr`,
  `amr`, `mfa_satisfied`, `age_seconds`), `request` (`acr_values`, `prompt`,
  `max_age`, `ui_locales`, `country`, `ip_risk`), `risk` (`score`; 0 until the
  risk engine in B6), `org` (`id`, `policy`; empty until organizations in
  B3), `vars` (values set by `set` nodes).
- **Validation at publish** (config kind validator): every `goto` names a node;
  every node is reachable from `start`; the graph has at least one terminal
  node (`complete` or `terminate`); every node type exists and its `config`
  satisfies the node type's JSON Schema; every declared outcome of every node
  has an entry; cycles are allowed only through nodes that show a screen
  (no silent infinite loops); variant flows exist and have the same purpose.
- **Compilation:** on bundle load, each flow compiles into an immutable state
  machine (`flow.Compiled`) held in a bundle-derived cache keyed by the bundle
  checksum.

**Node contract** (`internal/modules/flow/internal/engine`):

```go
type Node interface {
	Type() string
	Outcomes() []string            // outcomes the node can return
	ConfigSchema() []byte          // JSON Schema 2020-12 of its config
	Enter(ctx context.Context, rt *Runtime, cfg json.RawMessage) (Result, error)
	Submit(ctx context.Context, rt *Runtime, cfg json.RawMessage, in Input) (Result, error)
}
type Result struct {
	Screen  *ui.Screen // show this and wait for Submit; nil to continue
	Outcome string     // when Screen is nil: the outcome to route on
}
```

**Transactions.** A transaction is created by the OAuth authorize endpoint,
the Authentication API or the step-up endpoint and lives in Valkey
(ADR-0026), sealed with the environment's data key, with a TTL (default 15
minutes, setting `flow.transaction_ttl_seconds`). It records: ID
(`txn_…`), tenant and environment, flow name and **bundle version** (all later
steps load that bundle version, ADR-0003), current node, outcome history,
user ID once known, collected factors (`amr`) and resulting `acr`, attempt
counters, the originating request (authorization request reference, return
URL), locale, a binding to the browser (SHA-256 of a `__Host-portun_txn`
cookie) or to the native client (a transaction token returned once), and a
step counter that every submission must echo (replays and double submits fail
with `conflict`).

**Server-driven UI contract.** Every step returns a screen descriptor that
validates against `api/schemas/ui/screen.schema.json` (written by T1.0c):

```json
{
  "transaction_id": "txn_01…",
  "step": 3,
  "bundle_version": 42,
  "locale": "de-DE",
  "dir": "ltr",
  "screen": {
    "id": "password",
    "title": { "key": "login.password.title", "text": "Passwort eingeben" },
    "components": [
      { "type": "text", "key": "login.password.hint", "text": "…" },
      { "type": "input", "name": "password", "kind": "password",
        "autocomplete": "current-password", "required": true,
        "label": { "key": "common.password", "text": "Passwort" } },
      { "type": "button", "action": "submit", "label": { "key": "common.continue", "text": "Weiter" } },
      { "type": "link", "action": "alternative", "value": "forgot_password",
        "label": { "key": "login.forgot", "text": "Passwort vergessen?" } }
    ]
  },
  "messages": [ { "severity": "error", "code": "invalid_credentials", "key": "error.invalid_credentials", "text": "…" } ]
}
```

- Component types (closed list, extended only by changing the schema):
  `text`, `input` (kinds `text`, `email`, `tel`, `password`, `new_password`,
  `otp`, `number`), `button` (actions `submit`, `alternative`, `back`,
  `cancel`), `link`, `divider`, `checkbox`, `select`, `webauthn_create`,
  `webauthn_get` (with the `PublicKeyCredential*Options` JSON and `mediation`),
  `totp_enroll` (otpauth URI, secret in base32, QR as SVG data), `recovery_codes`
  (shown once), `scope_list` (consent), `polling` (cross-device magic link),
  `redirect` (enterprise SSO in B3), `idp_buttons` (B3), `hidden`.
- Text is sent both as a message key and as text already resolved in the
  chosen locale (DYN-10), so simple renderers show `text` and rich renderers
  may use their own catalogs.
- A completed transaction returns `{"completion": {"type": "redirect",
  "location": "…"}}` (browser journeys) or `{"completion": {"type": "session",
  …}}` (native and headless journeys).
- Inputs are submitted as `{"step": 3, "action": "submit", "inputs":
  {"password": "…"}}`. Secrets in inputs are never logged, stored in the
  transaction, or echoed.

## Consequences
- A new authentication method is a new node type, not a change to journeys.
- Renderers are dumb: the hosted Lit renderer (B1), native UI kits (UX-04)
  and customers' own UIs (UX-03) render the same descriptors.
- Pinning makes publishing safe mid-login; the bundle store must keep every
  version a live transaction can reference (at least the transaction TTL).
