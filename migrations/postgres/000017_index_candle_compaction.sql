-- +goose Up
CREATE INDEX asset_candles_compaction_idx ON asset_candles (interval_seconds, timestamp);
CREATE INDEX source_candles_compaction_idx ON source_candles (interval_seconds, timestamp);

-- +goose Down
DROP INDEX source_candles_compaction_idx;
DROP INDEX asset_candles_compaction_idx;
