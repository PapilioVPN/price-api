INSERT INTO symbols (asset_id, code, title, currency, is_active, description, color, icon_url, priority)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at;
