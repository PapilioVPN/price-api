-- +goose Up
CREATE TABLE bubble_pricing_settings (
    bubble_code VARCHAR(55) PRIMARY KEY,
    symbol_codes TEXT[] NOT NULL,
    aggregation VARCHAR(32) NOT NULL,
    group_priorities JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE bubble_pricing_settings;
