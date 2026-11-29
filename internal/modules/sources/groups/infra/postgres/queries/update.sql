UPDATE source_groups
SET title = $2,
    is_active = $3,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, title, code, is_active, created_at, updated_at;
