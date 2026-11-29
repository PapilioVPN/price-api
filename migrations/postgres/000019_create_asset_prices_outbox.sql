-- +goose Up
-- Native go-bridge v0.2.0 / Watermill PostgreSQLQueueSchema.
-- This table holds pending messages, not authoritative asset prices.
CREATE TABLE asset_prices_outbox (
    "offset" SERIAL PRIMARY KEY,
    uuid VARCHAR(36) NOT NULL,
    payload JSON DEFAULT NULL,
    metadata JSON DEFAULT NULL,
    acked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE asset_prices_outbox;
