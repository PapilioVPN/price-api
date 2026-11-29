INSERT INTO pricing_settings (id, engine_enabled, engine_interval_ns, max_concurrent_fetches)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET
    engine_enabled = EXCLUDED.engine_enabled,
    engine_interval_ns = EXCLUDED.engine_interval_ns,
    max_concurrent_fetches = EXCLUDED.max_concurrent_fetches,
    updated_at = clock_timestamp()
RETURNING engine_enabled, engine_interval_ns, max_concurrent_fetches, created_at, updated_at;
