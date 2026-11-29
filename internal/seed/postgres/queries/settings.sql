INSERT INTO pricing_settings (id,engine_enabled,engine_interval_ns,max_concurrent_fetches)
VALUES (1,TRUE,5000000000,8)
ON CONFLICT (id) DO NOTHING;
