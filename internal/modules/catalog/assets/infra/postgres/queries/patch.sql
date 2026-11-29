UPDATE assets
SET title = CASE WHEN $2 THEN $3 ELSE title END,
    is_active = CASE WHEN $4 THEN $5 ELSE is_active END,
    color = CASE WHEN $6 THEN $7 ELSE color END,
    icon_url = CASE WHEN $8 THEN $9 ELSE icon_url END,
    priority = CASE WHEN $10 THEN $11 ELSE priority END,
    is_hidden = CASE WHEN $12 THEN $13 ELSE is_hidden END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at, is_hidden;
