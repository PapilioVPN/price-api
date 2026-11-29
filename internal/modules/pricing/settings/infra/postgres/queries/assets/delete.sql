DELETE FROM asset_pricing_settings
WHERE asset_id = $1
RETURNING asset_id, is_active, interval_ns, aggregation, group_priorities, created_at, updated_at;
