INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation, group_priorities)
VALUES ($1, $2, $3, $4, COALESCE($5::jsonb, '[]'::jsonb))
ON CONFLICT (asset_id) DO UPDATE SET
    is_active = EXCLUDED.is_active,
    interval_ns = EXCLUDED.interval_ns,
    aggregation = EXCLUDED.aggregation,
    group_priorities = EXCLUDED.group_priorities,
    updated_at = clock_timestamp()
RETURNING asset_id, is_active, interval_ns, aggregation, group_priorities, created_at, updated_at;
