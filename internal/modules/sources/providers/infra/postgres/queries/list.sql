SELECT id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at
FROM providers
WHERE ($1::bigint IS NULL OR group_id = $1)
  AND ($2::text IS NULL OR strpos(lower(code), lower($2)) > 0 OR strpos(lower(title), lower($2)) > 0)
  AND ($3::boolean IS NULL OR is_active = $3)
ORDER BY id
LIMIT $4 OFFSET $5;
