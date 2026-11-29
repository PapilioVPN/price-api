SELECT c.asset_id, c.interval_seconds, c.timestamp, c.open, c.high, c.low, c.close, c.first_sample_at, c.last_sample_at
FROM asset_candles c
JOIN UNNEST($1::bigint[], $2::bigint[], $3::bigint[]) AS k(asset_id, interval_seconds, timestamp)
USING (asset_id, interval_seconds, timestamp);
