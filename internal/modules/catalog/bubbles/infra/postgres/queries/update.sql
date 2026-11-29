UPDATE bubbles
SET title = $2,
    is_active = $3,
    color = $4,
    icon_url = $5,
    priority = $6,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at;
