SELECT id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at
FROM fetchers
WHERE ($1::bigint IS NULL OR provider_id = $1)
  AND ($2::text IS NULL OR strpos(lower(code), lower($2)) > 0 OR strpos(lower(title), lower($2)) > 0)
  AND ($3::boolean IS NULL OR is_active = $3)
ORDER BY id
LIMIT $4 OFFSET $5;
