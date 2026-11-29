SELECT interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at
FROM source_candles
WHERE provider_id=$1 AND symbol_id=$2 AND interval_seconds=$3
 AND timestamp >= $4 AND timestamp < $5
ORDER BY timestamp;
