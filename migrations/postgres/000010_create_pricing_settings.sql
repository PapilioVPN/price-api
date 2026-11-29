-- +goose Up
CREATE TABLE pricing_settings (
    id SMALLINT PRIMARY KEY,
    engine_enabled BOOLEAN NOT NULL,
    engine_interval_ns BIGINT NOT NULL,
    max_concurrent_fetches INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE asset_pricing_settings (
    asset_id BIGINT PRIMARY KEY REFERENCES assets (id) ON DELETE CASCADE,
    is_active BOOLEAN NOT NULL,
    interval_ns BIGINT NOT NULL,
    aggregation VARCHAR(55) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE asset_pricing_settings;
DROP TABLE pricing_settings;
