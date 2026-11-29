SELECT id, title, code, is_active, color, icon_url, priority, created_at, updated_at
FROM bubbles
WHERE id = ANY($1::bigint[]);
