DELETE FROM symbols WHERE id = $1
RETURNING id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at;
