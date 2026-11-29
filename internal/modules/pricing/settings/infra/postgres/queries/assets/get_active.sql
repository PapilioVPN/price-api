SELECT asset_id, is_active, interval_ns, aggregation, group_priorities, created_at, updated_at
FROM asset_pricing_settings
WHERE is_active
ORDER BY asset_id;
