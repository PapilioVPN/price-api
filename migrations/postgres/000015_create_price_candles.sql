-- +goose Up
CREATE TABLE asset_candles (
    asset_id BIGINT NOT NULL,
    interval_seconds BIGINT NOT NULL,
    timestamp BIGINT NOT NULL,
    open BIGINT NOT NULL,
    high BIGINT NOT NULL,
    low BIGINT NOT NULL,
    close BIGINT NOT NULL,
    first_sample_at BIGINT NOT NULL,
    last_sample_at BIGINT NOT NULL,
    PRIMARY KEY (asset_id, interval_seconds, timestamp)
);

CREATE TABLE source_candles (
    provider_id BIGINT NOT NULL,
    symbol_id BIGINT NOT NULL,
    interval_seconds BIGINT NOT NULL,
    timestamp BIGINT NOT NULL,
    open BIGINT NOT NULL,
    high BIGINT NOT NULL,
    low BIGINT NOT NULL,
    close BIGINT NOT NULL,
    first_sample_at BIGINT NOT NULL,
    last_sample_at BIGINT NOT NULL,
    PRIMARY KEY (provider_id, symbol_id, interval_seconds, timestamp)
);

-- +goose Down
DROP TABLE source_candles;
DROP TABLE asset_candles;
