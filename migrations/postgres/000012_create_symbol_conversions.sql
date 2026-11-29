-- +goose Up
CREATE TABLE symbol_conversions (
    symbol_id BIGINT PRIMARY KEY REFERENCES symbols (id) ON DELETE CASCADE,
    to_currency VARCHAR(16) NOT NULL,
    multiplier TEXT NOT NULL,
    divisor TEXT NOT NULL,
    exchange_rate_code VARCHAR(55) NOT NULL,
    rounding_increment BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE symbol_conversions;
