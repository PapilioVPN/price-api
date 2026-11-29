SELECT EXISTS (
    SELECT 1 FROM asset_pricing_settings WHERE asset_id = $1 AND is_active
);
