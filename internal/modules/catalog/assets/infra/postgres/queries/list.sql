SELECT id, title, code, is_active, color, icon_url, priority, created_at, updated_at, is_hidden
FROM assets
WHERE ($1::text IS NULL OR strpos(lower(code), lower($1)) > 0 OR strpos(lower(title), lower($1)) > 0)
  AND ($2::boolean IS NULL OR is_active = $2)
ORDER BY priority, id
LIMIT $3 OFFSET $4;
