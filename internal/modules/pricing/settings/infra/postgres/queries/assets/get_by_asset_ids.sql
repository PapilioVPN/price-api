SELECT asset_id, is_active, interval_ns, aggregation, group_priorities, created_at, updated_at
FROM asset_pricing_settings
WHERE asset_id = ANY($1::bigint[]);
