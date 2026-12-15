# Local development

How to build Portun, run the local stack with Docker Compose, call the APIs
and verify the audit trail. Everything here is for development: the Compose
file and `.env.example` use public, throw-away credentials.

Requirements: Docker with the Compose plugin, `make`, `curl`. Go is only
needed to run the tests or build outside Docker (the Makefile pins Go 1.27.4).

## Build

```bash
make tools                  # pinned developer tools into ./bin (once)
make build                  # compile every package
make image                  # build the container image portun:dev
docker run --rm portun:dev version
```

The image (`deploy/docker/Dockerfile`) is a multi-stage build: Go 1.27.4 builds
static `portun` and `portunctl` binaries (`CGO_ENABLED=0`, `-trimpath`, version
and commit stamped with `-ldflags`) and a distroless, non-root image
(UID 65532, entrypoint `/portun`, default command `serve`) carries them. The
writable volume is `/var/lib/portun` (audit spool, local KMS file, embedded NATS
store, tenant exports); everything else can be read-only.

Behind a TLS-inspecting proxy the module download needs the proxy's CA:
`docker build --secret id=cabundle,src=/path/ca-bundle.pem ...`, or for Compose
`PORTUN_BUILD_CA_BUNDLE=/path/ca-bundle.pem make compose-up`.

## Run the stack

```bash
make compose-up             # copies deploy/compose/.env.example to .env if needed
make compose-down           # stops everything and deletes the volumes
```

| Service | Purpose | Address |
|---------|---------|---------|
| `postgres` | PostgreSQL 19, `wal_level=logical` (needed by the audit reconciler) | `localhost:5432` (user `postgres`, database `portun`) |
| `openbao` | KMS, dev mode (in memory) | `http://localhost:8200` |
| `openbao-init` | one-shot: enables the transit engine with `disable_upsert=true` | |
| `mailpit` | captures email | UI `http://localhost:8025`, SMTP `localhost:1025` |
| `lgtm` | Grafana, Tempo, Loki, Prometheus (OTLP) | Grafana `http://localhost:3000` |
| `portun-migrate` | one-shot: `portun migrate --bootstrap-roles --reconciler-publication` | |
| `portun` | the all-in-one server | `http://localhost:8080` |

`portun` starts after `portun-migrate` and `openbao-init` finished
successfully (Compose `depends_on` with `service_completed_successfully`). The
distroless image has no shell and no curl, so the `portun` service has no
container health check; check the server from the host:

```bash
curl -fsS http://localhost:8080/healthz/live      # the process serves HTTP
curl -fsS http://localhost:8080/healthz/ready     # database, bus and audit spool are usable
docker compose -f deploy/compose/compose.yaml logs -f portun
```

OpenBao runs in dev mode, so its keys are lost when it restarts, while
PostgreSQL keeps its data in a volume. If only `openbao` is restarted, `portun`
fails to start until both are reset: use `make compose-down` and
`make compose-up`. To use the file-backed local KMS instead, set
`PORTUN_KMS_PROVIDER=local` in `deploy/compose/.env` (its key file is in the
`portun-data` volume).

The audit checkpoints are timestamped by an RFC 3161 authority
(`PORTUN_AUDIT_TSA_URL`, default `http://timestamp.digicert.com`). Without
outbound internet access the checkpointer logs `audit checkpoint run failed`
every minute and retries; everything else works.

All settings are environment variables with the prefix `PORTUN_`; the package
documentation of `internal/app/portun` lists each one with its default and
whether it is required or secret.

## The bootstrap operator token

Release B0 authenticates the Platform and Management APIs with one bootstrap
operator bearer token. The server is configured with the token's SHA-256 digest
(`PORTUN_API_OPERATOR_TOKEN_SHA256`), never the token. Create your own:

```bash
TOKEN="$(openssl rand -base64 32 | tr -d '=+/')"
printf '%s' "$TOKEN" | sha256sum | cut -d' ' -f1      # the digest; on macOS: shasum -a 256
```

Put the digest into `deploy/compose/.env` and restart `portun`. The value in
`.env.example` is the digest of the public development token
`portun-dev-operator-token`, which the examples below use.

## Call the Platform API

```bash
export TOKEN=portun-dev-operator-token
curl -sS -X POST http://localhost:8080/platform/v1/tenants \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: create-acme-1' -H 'Change-Reason: local development' \
  -d '{"slug":"acme","name":"Acme","region":"local","plan":"standard"}'
curl -sS http://localhost:8080/platform/v1/tenants -H "Authorization: Bearer $TOKEN"
```

Creating a tenant provisions its development, staging and production
environments, their host names (`<slug>-<environment>.portun.localhost`) and its
key-encryption key. Writes need `Change-Reason`; `POST` requests take an
`Idempotency-Key`.

## Call the Management API

The Management API serves a tenant: the tenant is resolved from the request's
host name, so send the production host of the tenant (`*.localhost` names
resolve to the loopback address on most systems; otherwise use `-H Host:`).
The configuration kinds are registered by the modules that own them; this
release registers none, so object operations answer `422` for every kind until
a module registers its kinds (`internal/app/portun`, `Options.ConfigRegistry`).

```bash
HOST=acme-production.portun.localhost
curl -sS "http://localhost:8080/v1/audit/events" -H "Authorization: Bearer $TOKEN" -H "Host: $HOST"
curl -sS -X POST http://localhost:8080/v1/audit:verify -H "Authorization: Bearer $TOKEN" -H "Host: $HOST" \
  -H 'Content-Type: application/json' -H 'Change-Reason: local check' -d '{}'
```

The OpenAPI specifications are in `api/openapi/platform` and
`api/openapi/management`.

## Verify the audit trail

`portunctl audit verify` recomputes the hash chain, checkpoints, signatures and
timestamp tokens of a chain (`platform` or a tenant ID). It connects as
`portun_platform` (the password is in `.env`) and records its own access in the
audit trail first. The `portun` image contains `portunctl`:

```bash
. deploy/compose/.env
docker run --rm --network portun_default \
  -e PORTUN_AUDIT_DB_URL="postgres://portun_platform:${PORTUN_DB_PLATFORM_PASSWORD}@postgres:5432/portun?sslmode=disable" \
  --entrypoint /portunctl portun:dev \
  audit verify --tenant platform --actor "$USER" --reason "local check"
```

The image name is `portun-portun` when Compose built it and `portun:dev` after
`make image`. With `portunctl` built on the host (`go build ./cmd/portunctl`),
use `postgres://portun_platform:...@localhost:5432/portun?sslmode=disable`.
Add `--tenant ten_...` for a tenant's chain, `--tsa-roots roots.pem
--require-tsa` to require verified timestamp tokens, and `export` to write a
chain for offline verification (`audit verify --file export.jsonl`).

## Tests

```bash
make test                   # unit tests
make test-integration       # integration tests (real PostgreSQL in Docker)
make gates                  # every gate CI runs
```

`internal/app/portun` holds an integration test that runs the whole assembled
server in process: migrations, readiness, a tenant through the Platform API, a
configuration through the Management API, the audit writer, checkpoints,
chain verification, graceful shutdown and a restart.
