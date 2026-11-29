SELECT asset_id, interval_ns
FROM asset_pricing_settings
WHERE is_active
ORDER BY asset_id;
