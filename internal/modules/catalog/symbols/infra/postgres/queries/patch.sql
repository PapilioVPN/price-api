UPDATE symbols
SET title = CASE WHEN $2 THEN $3 ELSE title END,
    currency = CASE WHEN $4 THEN $5 ELSE currency END,
    is_active = CASE WHEN $6 THEN $7 ELSE is_active END,
    description = CASE WHEN $8 THEN $9 ELSE description END,
    color = CASE WHEN $10 THEN $11 ELSE color END,
    icon_url = CASE WHEN $12 THEN $13 ELSE icon_url END,
    priority = CASE WHEN $14 THEN $15 ELSE priority END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at;
