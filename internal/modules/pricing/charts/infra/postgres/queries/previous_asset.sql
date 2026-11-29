SELECT close FROM asset_candles
WHERE asset_id=$1 AND (interval_seconds IN ($2, 3600) OR interval_seconds BETWEEN 28*86400 AND 31*86400) AND timestamp < $3 AND last_sample_at < $3
ORDER BY last_sample_at DESC LIMIT 1;
