UPDATE providers
SET group_id = CASE WHEN $2 THEN $3 ELSE group_id END,
    title = CASE WHEN $4 THEN $5 ELSE title END,
    is_active = CASE WHEN $6 THEN $7 ELSE is_active END,
    website_url = CASE WHEN $8 THEN $9 ELSE website_url END,
    icon_url = CASE WHEN $10 THEN $11 ELSE icon_url END,
    color = CASE WHEN $12 THEN $13 ELSE color END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at;
