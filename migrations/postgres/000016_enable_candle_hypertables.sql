-- +goose Up
CREATE EXTENSION IF NOT EXISTS timescaledb WITH SCHEMA public;

SELECT public.create_hypertable('asset_candles', 'timestamp',
    chunk_time_interval => 604800000::bigint,
    create_default_indexes => FALSE, migrate_data => TRUE);
SELECT public.create_hypertable('source_candles', 'timestamp',
    chunk_time_interval => 604800000::bigint,
    create_default_indexes => FALSE, migrate_data => TRUE);

-- +goose Down
CREATE TABLE asset_candles_plain (LIKE asset_candles INCLUDING ALL);
INSERT INTO asset_candles_plain SELECT * FROM asset_candles;
DROP TABLE asset_candles;
ALTER TABLE asset_candles_plain RENAME TO asset_candles;

CREATE TABLE source_candles_plain (LIKE source_candles INCLUDING ALL);
INSERT INTO source_candles_plain SELECT * FROM source_candles;
DROP TABLE source_candles;
ALTER TABLE source_candles_plain RENAME TO source_candles;
