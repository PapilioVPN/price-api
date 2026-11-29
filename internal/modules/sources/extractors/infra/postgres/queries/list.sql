SELECT id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at
FROM extractors
WHERE ($1::bigint IS NULL OR fetcher_id = $1)
  AND ($2::bigint IS NULL OR symbol_id = $2)
  AND ($3::text IS NULL OR strpos(lower(code), lower($3)) > 0 OR strpos(lower(title), lower($3)) > 0)
  AND ($4::boolean IS NULL OR is_active = $4)
ORDER BY id
LIMIT $5 OFFSET $6;
