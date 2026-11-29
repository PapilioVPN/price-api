SELECT id, title, code, is_active, color, icon_url, priority, created_at, updated_at
FROM bubbles
WHERE code = ANY($1::text[]);
