SELECT id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at
FROM symbols WHERE asset_id = $1
ORDER BY priority, id;
