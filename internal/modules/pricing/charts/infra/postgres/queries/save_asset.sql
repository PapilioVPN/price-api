INSERT INTO asset_candles (asset_id, interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (asset_id, interval_seconds, timestamp) DO UPDATE SET open=EXCLUDED.open, high=EXCLUDED.high, low=EXCLUDED.low, close=EXCLUDED.close, first_sample_at=EXCLUDED.first_sample_at, last_sample_at=EXCLUDED.last_sample_at;
