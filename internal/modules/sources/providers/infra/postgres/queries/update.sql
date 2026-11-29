UPDATE providers
SET group_id = $2,
    title = $3,
    is_active = $4,
    website_url = $5,
    icon_url = $6,
    color = $7,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at;
