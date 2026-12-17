-- KMS keys whose destruction was committed with a tenant deletion but not yet
-- carried out in the KMS. The row is written in the deleting transaction (it
-- rolls back with it) and removed after the KMS destroyed the key; a worker
-- retries rows that remain. Platform-level and ephemeral, like the API
-- idempotency cache: no tenant data, excluded from audit reconciliation.

-- +goose Up
CREATE TABLE keys.pending_destroys (
    ref        text        PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
GRANT SELECT, INSERT, DELETE ON keys.pending_destroys TO portun_platform;

-- +goose Down
DROP TABLE keys.pending_destroys;
