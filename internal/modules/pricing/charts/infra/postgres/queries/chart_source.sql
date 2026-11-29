SELECT public.time_bucket($6::bigint * 1000, timestamp) AS bucket, $6::bigint,
 public.first(open, first_sample_at), max(high), min(low), public.last(close, last_sample_at),
 min(first_sample_at), max(last_sample_at)
FROM source_candles
WHERE provider_id=$1 AND symbol_id=$2 AND (interval_seconds=$3 OR (interval_seconds=3600 AND $6::bigint % 3600=0))
 AND timestamp >= $4 AND timestamp < $5
GROUP BY bucket
ORDER BY bucket;
