WITH selected AS (
    SELECT provider_id, symbol_id, interval_seconds, timestamp FROM source_candles
    WHERE interval_seconds=$1 AND timestamp < $2
    ORDER BY timestamp, provider_id, symbol_id LIMIT $4
), moved AS (
    DELETE FROM source_candles c USING selected
    WHERE c.provider_id=selected.provider_id AND c.symbol_id=selected.symbol_id AND c.interval_seconds=selected.interval_seconds AND c.timestamp=selected.timestamp
    RETURNING c.*
), buckets AS (
    SELECT moved.*, CASE WHEN $3::bigint > 0
        THEN public.time_bucket($3::bigint * 1000, timestamp)
        ELSE (extract(epoch FROM date_trunc('month', TIMESTAMP 'epoch' + (timestamp / 1000) * INTERVAL '1 second')) * 1000)::bigint
        END AS bucket
    FROM moved
), saved AS (
    INSERT INTO source_candles AS existing
        (provider_id, symbol_id, interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at)
    SELECT provider_id, symbol_id, CASE WHEN $3::bigint > 0 THEN $3::bigint
        ELSE extract(epoch FROM (date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second') + INTERVAL '1 month')
            - date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second'))::bigint END,
        bucket, public.first(open, first_sample_at), max(high), min(low), public.last(close, last_sample_at),
        min(first_sample_at), max(last_sample_at)
    FROM buckets GROUP BY provider_id, symbol_id, bucket
    ON CONFLICT (provider_id, symbol_id, interval_seconds, timestamp) DO UPDATE SET
        open=CASE WHEN EXCLUDED.first_sample_at < existing.first_sample_at THEN EXCLUDED.open ELSE existing.open END,
        high=greatest(existing.high, EXCLUDED.high), low=least(existing.low, EXCLUDED.low),
        close=CASE WHEN EXCLUDED.last_sample_at >= existing.last_sample_at THEN EXCLUDED.close ELSE existing.close END,
        first_sample_at=least(existing.first_sample_at, EXCLUDED.first_sample_at),
        last_sample_at=greatest(existing.last_sample_at, EXCLUDED.last_sample_at)
    RETURNING 1
)
SELECT (SELECT count(*) FROM moved), (SELECT count(*) FROM saved);
