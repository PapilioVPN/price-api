DELETE FROM source_groups WHERE id = $1
RETURNING id, title, code, is_active, created_at, updated_at;
