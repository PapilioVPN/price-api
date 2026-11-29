SELECT public.time_bucket($5::bigint * 1000, timestamp) AS bucket, $5::bigint,
 public.first(open, first_sample_at), max(high), min(low), public.last(close, last_sample_at),
 min(first_sample_at), max(last_sample_at)
FROM asset_candles
WHERE asset_id=$1 AND (interval_seconds=$2 OR (interval_seconds=3600 AND $5::bigint % 3600=0))
 AND timestamp >= $3 AND timestamp < $4
GROUP BY bucket
ORDER BY bucket;
