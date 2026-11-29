WITH selected AS (
    SELECT asset_id, interval_seconds, timestamp FROM asset_candles
    WHERE interval_seconds=$1 AND timestamp < $2
    ORDER BY timestamp, asset_id LIMIT $4
), moved AS (
    DELETE FROM asset_candles c USING selected
    WHERE c.asset_id=selected.asset_id AND c.interval_seconds=selected.interval_seconds AND c.timestamp=selected.timestamp
    RETURNING c.*
), buckets AS (
    SELECT moved.*, CASE WHEN $3::bigint > 0
        THEN public.time_bucket($3::bigint * 1000, timestamp)
        ELSE (extract(epoch FROM date_trunc('month', TIMESTAMP 'epoch' + (timestamp / 1000) * INTERVAL '1 second')) * 1000)::bigint
        END AS bucket
    FROM moved
), saved AS (
    INSERT INTO asset_candles AS existing
        (asset_id, interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at)
    SELECT asset_id, CASE WHEN $3::bigint > 0 THEN $3::bigint
        ELSE extract(epoch FROM (date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second') + INTERVAL '1 month')
            - date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second'))::bigint END,
        bucket, public.first(open, first_sample_at), max(high), min(low), public.last(close, last_sample_at),
        min(first_sample_at), max(last_sample_at)
    FROM buckets GROUP BY asset_id, bucket
    ON CONFLICT (asset_id, interval_seconds, timestamp) DO UPDATE SET
        open=CASE WHEN EXCLUDED.first_sample_at < existing.first_sample_at THEN EXCLUDED.open ELSE existing.open END,
        high=greatest(existing.high, EXCLUDED.high), low=least(existing.low, EXCLUDED.low),
        close=CASE WHEN EXCLUDED.last_sample_at >= existing.last_sample_at THEN EXCLUDED.close ELSE existing.close END,
        first_sample_at=least(existing.first_sample_at, EXCLUDED.first_sample_at),
        last_sample_at=greatest(existing.last_sample_at, EXCLUDED.last_sample_at)
    RETURNING 1
)
SELECT (SELECT count(*) FROM moved), (SELECT count(*) FROM saved);
