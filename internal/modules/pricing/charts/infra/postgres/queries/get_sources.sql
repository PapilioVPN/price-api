SELECT c.provider_id, c.symbol_id, c.interval_seconds, c.timestamp, c.open, c.high, c.low, c.close, c.first_sample_at, c.last_sample_at
FROM source_candles c
JOIN UNNEST($1::bigint[], $2::bigint[], $3::bigint[], $4::bigint[]) AS k(provider_id, symbol_id, interval_seconds, timestamp)
USING (provider_id, symbol_id, interval_seconds, timestamp);
