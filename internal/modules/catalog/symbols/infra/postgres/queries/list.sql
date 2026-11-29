SELECT id, asset_id, title, code, currency, is_active, description, color, icon_url, priority, created_at, updated_at
FROM symbols
WHERE ($1::bigint IS NULL OR asset_id = $1)
  AND ($2::text IS NULL OR strpos(lower(code), lower($2)) > 0 OR strpos(lower(title), lower($2)) > 0)
  AND ($3::boolean IS NULL OR is_active = $3)
ORDER BY priority, id
LIMIT $4 OFFSET $5;
