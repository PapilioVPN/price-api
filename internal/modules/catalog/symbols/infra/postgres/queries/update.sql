UPDATE symbols
SET title = $2,
    currency = $3,
    is_active = $4,
    description = $5,
    color = $6,
    icon_url = $7,
    priority = $8,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at;
