SELECT id, title, code, is_active, color, icon_url, priority, created_at, updated_at, is_hidden
FROM assets
WHERE code = ANY($1::text[]);
