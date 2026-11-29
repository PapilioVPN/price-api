SELECT id, title, code, is_active, created_at, updated_at
FROM source_groups
WHERE code = ANY($1::text[]);
