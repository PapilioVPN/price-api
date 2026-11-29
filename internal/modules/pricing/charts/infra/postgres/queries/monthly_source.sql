WITH buckets AS (
    SELECT (extract(epoch FROM date_trunc('month', TIMESTAMP 'epoch' + (timestamp / 1000) * INTERVAL '1 second')) * 1000)::bigint AS bucket,
        open, high, low, close, first_sample_at, last_sample_at
    FROM source_candles
    WHERE provider_id=$1 AND symbol_id=$2
      AND (interval_seconds IN ($3,3600) OR interval_seconds BETWEEN 28*86400 AND 31*86400)
      AND timestamp >= $4 AND timestamp < $5
)
SELECT bucket, extract(epoch FROM
    (date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second') + INTERVAL '1 month')
    - date_trunc('month', TIMESTAMP 'epoch' + (bucket / 1000) * INTERVAL '1 second'))::bigint,
    public.first(open, first_sample_at), max(high), min(low), public.last(close, last_sample_at),
    min(first_sample_at), max(last_sample_at)
FROM buckets GROUP BY bucket ORDER BY bucket;
