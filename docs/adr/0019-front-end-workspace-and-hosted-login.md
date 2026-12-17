# ADR-0019: Front-end workspace and the hosted-login renderer

- Status: proposed (this ADR covers the workspace and the hosted-login renderer needed in B1; the console and design system are added to it in B4)
- Date: 2026-12-17
- Deciders: Principal Architect, under the approved plan (D-18, [11 §8](../plan/11-admin-ui.md#8-front-end-technology), [08 §1.6](../plan/08-engineering-standards.md#16-version-baseline-verified-21-november-2026), ADR-0004)

## Context
B1 needs a hosted login that renders the flow engine's screen descriptors
(DYN-04) in the browser, works with passkeys (including autofill), runs under a
strict Content Security Policy, and is tested end to end with Playwright and
virtual authenticators. It is the first front-end code in the repository, so
the workspace, toolchain pins and gates are decided here.

## Decision
- **Workspace:** `web/` is a pnpm workspace (`web/pnpm-workspace.yaml`) with
  packages `web/login` (the renderer) and `web/e2e` (Playwright tests).
  Every dependency is pinned exactly in `package.json` and locked in
  `pnpm-lock.yaml`; pincheck already checks `package.json`.
- **Toolchain** (exact versions):
  | Tool | Version | License | Note |
  |------|---------|---------|------|
  | Node.js | 26.13.1 | MIT | Downloaded by `make web-tools` from nodejs.org with the published SHA-256 (`5c063e46bab0fbc1c17cc445d7ff129cbdcd0471be6ed83b6ab864f8143bc864` for linux-x64), like the pinned Go toolchain; plan baseline |
  | pnpm | 12.21.0 | MIT | `packageManager` field; plan baseline |
  | TypeScript | 7.0.2 | Apache-2.0 | plan baseline |
  | Vite | 8.3.8 | MIT | plan baseline |
  | Lit | 3.3.3 | BSD-3-Clause | plan baseline |
  | Vitest | 5.1.1 | MIT | plan baseline |
  | ESLint, typescript-eslint, Prettier | 10.15.0, 8.73.0, 3.10.1 | MIT, MIT, MIT | plan baseline |
  | @playwright/test | 1.63.0 | Apache-2.0 | matches the Chromium build preinstalled in this environment (revision 1243, Chrome 153.0.8010.12, `PLAYWRIGHT_BROWSERS_PATH=/opt/pw-browsers`); the baseline's 1.65.1 needs a browser download that this environment's network refuses. CI installs the browsers of the pinned version |
  | @axe-core/playwright, axe-core | 4.14.1 | MPL-2.0 | accessibility checks |
- **Renderer (`web/login`):** Lit web components, no framework runtime besides
  Lit. One component per descriptor component type (`portun-input`,
  `portun-button`, `portun-webauthn-get`, …) and a `portun-flow` element that
  drives a transaction through the Authentication API (`/v1/auth`). Types are
  generated from `api/schemas/ui/screen.schema.json` with a pinned
  `json-schema-to-typescript` 16.0.0 (MIT) script, so the renderer and the
  server share one contract. Theming through CSS custom properties only
  (`--portun-*`; full design tokens arrive with UX-19 in B4).
- **Serving:** `make web-build` builds into `internal/api/hostedui/dist/`,
  which is committed and embedded into the binary with `embed`, and served at
  `/login/` with `Cache-Control: public, max-age=31536000, immutable` for
  content-hashed assets and `no-store` for `index.html`. `make web-check`
  rebuilds and fails if the committed `dist/` differs (like
  `generate-check`).
- **Security:** the page loads only same-origin assets; CSP
  `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'
  data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none';
  base-uri 'none'`; no inline scripts or styles; Trusted Types required
  (`require-trusted-types-for 'script'`); all API calls `credentials:
  "same-origin"` with the CSRF header from `httpx.CSRF`.
- **Accessibility and localization:** semantic HTML inside components,
  labels from descriptors, focus management on screen change, `dir` and
  `lang` from the descriptor, axe checks with zero violations in every
  Playwright journey (WCAG 2.2 AA target).
- **Gates:** `make web-lint web-test web-build web-check e2e` (`e2e` needs
  Docker and the browser). `make gates` adds `web-lint web-test web-check`;
  `e2e` runs in `test-e2e` (CI and the B1 integration task).

## Consequences
- The hosted login is a static bundle in the binary; no Node.js at runtime.
- Front-end pins follow D-15 exactly; the Playwright pin is tied to the
  installed browser build and changes only together with it.
