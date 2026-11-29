INSERT INTO bubbles (code, title, is_active, color, icon_url, priority)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at;
