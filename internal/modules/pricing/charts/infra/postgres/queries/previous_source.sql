SELECT close FROM source_candles
WHERE provider_id=$1 AND symbol_id=$2 AND (interval_seconds IN ($3, 3600) OR interval_seconds BETWEEN 28*86400 AND 31*86400) AND timestamp < $4 AND last_sample_at < $4
ORDER BY last_sample_at DESC LIMIT 1;
