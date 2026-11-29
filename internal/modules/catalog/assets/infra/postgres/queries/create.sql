INSERT INTO assets (code, title, is_active, color, icon_url, priority, is_hidden)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at, is_hidden;
