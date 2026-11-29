INSERT INTO source_groups (code, title, is_active)
VALUES ($1, $2, $3)
RETURNING id, title, code, is_active, created_at, updated_at;
