UPDATE source_groups
SET title = CASE WHEN $2 THEN $3 ELSE title END,
    is_active = CASE WHEN $4 THEN $5 ELSE is_active END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, title, code, is_active, created_at, updated_at;
