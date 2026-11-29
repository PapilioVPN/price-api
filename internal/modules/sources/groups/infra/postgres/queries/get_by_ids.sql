SELECT id, title, code, is_active, created_at, updated_at
FROM source_groups
WHERE id = ANY($1::bigint[]);
