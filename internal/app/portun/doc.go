// Package portun assembles the all-in-one Portun binary (ADR-0001): the
// command dispatch of cmd/portun, the configuration of the process, the
// database migration command and the long-running server that wires every
// module, the API handlers and the background workers.
//
// cmd/portun contains nothing but a call into Main (ADR-0016), so everything
// the binary does is testable in process.
//
// # Commands
//
//	portun serve                     run the server until SIGINT or SIGTERM
//	portun migrate [--bootstrap-roles] [--reconciler-publication]
//	portun version                   print the build information as JSON
//
// Exit status: 0 after a clean run, 1 for a startup or runtime failure
// (logged or printed), 2 for a usage error.
//
// # Environment (prefix PORTUN_)
//
// Every setting comes from the environment (twelve-factor); no file is read
// except the ones named by a *_FILE variable. Secret values are held in
// secret.String and never logged. "Required" means the process refuses to
// start without it.
//
// Common to serve and migrate:
//
//	PORTUN_LOG_LEVEL                debug|info|warn|error   default info
//
// serve, general:
//
//	PORTUN_BASE_DOMAIN              required  domain of the default tenant hosts
//	                                (<slug>-<environment>.<BASE_DOMAIN>)
//	PORTUN_DATA_DIR                 default /var/lib/portun  writable volume for the
//	                                audit spool, the local KMS file, the embedded
//	                                NATS store and tenant exports
//	PORTUN_INSTANCE_ID              default host name  identifies this process
//	                                (bus consumer names); [A-Za-z0-9_-], 1-64
//	PORTUN_REGION                   default local   recorded in audit events
//	PORTUN_CELL                     default empty   recorded in audit events
//	PORTUN_SHUTDOWN_TIMEOUT         default 25s     budget of the whole graceful shutdown
//	PORTUN_TRUSTED_PROXIES          default empty   comma-separated CIDRs or IPs of
//	                                reverse proxies whose X-Forwarded-For is trusted
//
// serve, HTTP (httpx.ServerConfig; PORTUN_HTTP_SHUTDOWN_TIMEOUT is not used,
// the drain budget is PORTUN_SHUTDOWN_TIMEOUT):
//
//	PORTUN_HTTP_ADDR                default :8080
//	PORTUN_HTTP_READ_HEADER_TIMEOUT default 5s
//	PORTUN_HTTP_READ_TIMEOUT        default 30s
//	PORTUN_HTTP_WRITE_TIMEOUT       default 30s
//	PORTUN_HTTP_IDLE_TIMEOUT        default 120s
//	PORTUN_HTTP_MAX_HEADER_BYTES    default 65536
//	PORTUN_HTTP_TLS_CERT_FILE       optional (with TLS_KEY_FILE enables TLS)
//	PORTUN_HTTP_TLS_KEY_FILE        optional
//	PORTUN_HTTP_TLS_MIN_VERSION     default 1.3 (1.2 allowed)
//
// serve, database (db.Config):
//
//	PORTUN_DB_APP_URL               required, secret  portun_app connection URL
//	PORTUN_DB_PLATFORM_URL          required, secret  portun_platform connection URL
//	                                (also the audit writer's lock session)
//	PORTUN_DB_MAX_CONNS             default 20
//	PORTUN_DB_PLATFORM_MAX_CONNS    default 5
//	PORTUN_DB_CONNECT_TIMEOUT       default 5s
//	PORTUN_DB_STATEMENT_TIMEOUT     default 30s
//	PORTUN_DB_IDLE_IN_TRANSACTION_TIMEOUT default 60s
//	PORTUN_DB_MAX_CONN_LIFETIME     default 1h
//	PORTUN_DB_MAX_CONN_IDLE_TIME    default 10m
//	PORTUN_DB_APPLICATION_NAME      default portun
//
// serve, event bus (bus.Config; empty URL starts the embedded NATS server
// with JetStream, stored in PORTUN_BUS_EMBEDDED_STORE_DIR, default
// PORTUN_DATA_DIR/nats):
//
//	PORTUN_BUS_URL                  default empty (embedded)  comma-separated NATS URLs
//	PORTUN_BUS_CREDS                optional, secret  NATS credentials or token
//	PORTUN_BUS_TLS_CA_FILE          optional
//	PORTUN_BUS_ALLOW_INSECURE       default false  plaintext to an external server
//	PORTUN_BUS_REPLICAS             default 1
//	PORTUN_BUS_EMBEDDED_STORE_DIR   default PORTUN_DATA_DIR/nats
//	PORTUN_BUS_EMBEDDED_*           other embedded server settings (HOST, PORT, ...)
//	PORTUN_BUS_*                    timeouts and stream ages, see bus.Config
//
// serve, key management:
//
//	PORTUN_KMS_PROVIDER             local (default) | openbao
//	PORTUN_KMS_LOCAL_FILE           default PORTUN_DATA_DIR/kms.json  (local)
//	PORTUN_KMS_LOCAL_MASTER_KEY     required for local, secret  32 bytes, base64
//	PORTUN_KMS_OPENBAO_ADDR         required for openbao  base URL
//	PORTUN_KMS_OPENBAO_TOKEN        required for openbao, secret
//	PORTUN_KMS_OPENBAO_MOUNT        default transit
//	PORTUN_KMS_OPENBAO_CA_CERT_FILE optional
//	PORTUN_KMS_OPENBAO_TIMEOUT      default 10s
//	PORTUN_KMS_OPENBAO_ALLOW_INSECURE_HTTP default false (development only)
//
// serve, API:
//
//	PORTUN_API_OPERATOR_TOKEN_SHA256 required  hex SHA-256 of the bootstrap
//	                                operator bearer token (a digest, not a secret)
//
// serve, audit:
//
//	PORTUN_AUDIT_FINGERPRINT_ROOT   required, secret  base64, at least 32 bytes
//	PORTUN_AUDIT_TSA_URL            required  RFC 3161 timestamp authority URL
//	PORTUN_AUDIT_TSA_ROOTS_FILE     optional  PEM roots that verify timestamp tokens
//	PORTUN_AUDIT_CHECKPOINT_INTERVAL default 1m
//	PORTUN_AUDIT_RETENTION_INTERVAL default 1h
//	PORTUN_AUDIT_SPOOL_DIR          default PORTUN_DATA_DIR/spool
//	PORTUN_AUDIT_SPOOL_MAX_BYTES    default 0 (derived: 24 h outage at 20 events/s)
//
// serve, outbox relay (outbox.RelayConfig): PORTUN_OUTBOX_BATCH_SIZE,
// PORTUN_OUTBOX_POLL_INTERVAL, PORTUN_OUTBOX_ERROR_BACKOFF,
// PORTUN_OUTBOX_REPUBLISH_AFTER.
//
// serve, reconciliation (the reconciler runs only when the URL is set):
//
//	PORTUN_RECONCILER_REPLICATION_URL optional, secret  role with REPLICATION
//	PORTUN_RECONCILER_SLOT          default portun_audit_reconciler
//	PORTUN_RECONCILER_PUBLICATION   default portun_audit
//
// serve, telemetry (telemetry.Config; the standard OTEL_EXPORTER_OTLP_* and
// OTEL_RESOURCE_ATTRIBUTES variables are honored as well):
//
//	PORTUN_TELEMETRY_OTLP_ENDPOINT  default empty (no export)
//	PORTUN_TELEMETRY_OTLP_INSECURE  default false
//	PORTUN_TELEMETRY_SERVICE_NAME, _SERVICE_INSTANCE_ID, _SAMPLING_RATIO,
//	_SAMPLING_DISABLED, _EXPORT_TIMEOUT, _METRIC_INTERVAL
//
// migrate:
//
//	PORTUN_DB_OWNER_URL             required, secret  the migration owner
//	PORTUN_DB_APP_PASSWORD          secret  with --bootstrap-roles (min 16 chars)
//	PORTUN_DB_PLATFORM_PASSWORD     secret  with --bootstrap-roles (min 16 chars)
//	PORTUN_RECONCILER_PUBLICATION   default portun_audit  with --reconciler-publication
//
// # Startup order (serve)
//
//  1. configuration, logger, telemetry
//  2. database (verifies the two roles), KMS (OpenBao: mount check)
//  3. event bus (embedded or external) and its streams
//  4. key store; the platform key-encryption key and the audit checkpoint
//     signing key are created when missing (see Bootstrap)
//  5. audit: registry with every module's events, spool, Auditor
//  6. modules: tenancy, configuration; idempotency store
//  7. HTTP handlers (Platform API, Management API, health) and the server
//  8. workers: HTTP server, outbox relay, spool shipper, audit writer,
//     checkpointer, retention, idempotency purge, configuration module,
//     reconciler (only with a replication URL)
//
// # Shutdown order (serve)
//
// On SIGINT or SIGTERM the root context is canceled: the HTTP server stops
// accepting and drains in-flight requests; then the workers are canceled and
// awaited; then the tenancy module (running exports), the spool, the bus, the
// database pools and telemetry are closed, in that order. The whole sequence
// is bounded by PORTUN_SHUTDOWN_TIMEOUT.
//
// # Bootstrap
//
// The platform key-encryption key (KEK) is created through an audited
// platform change (event platform_kek.created) when keys.tenant_keks has no
// row for the platform (zero tenant); it is skipped when present, and a
// concurrent creation by another instance is recognized as "exists". The
// checkpoint signing key is the KMS key named audit-checkpoints: it is
// created when missing, and a conflict means it exists. Its reference is
// "local:audit-checkpoints" for the local provider and
// "openbao:<mount>/audit-checkpoints" for OpenBao.
package portun
