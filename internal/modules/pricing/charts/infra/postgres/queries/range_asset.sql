SELECT interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at
FROM asset_candles
WHERE asset_id=$1 AND interval_seconds=$2
 AND timestamp >= $3 AND timestamp < $4
ORDER BY timestamp;
