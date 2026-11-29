INSERT INTO providers (code, group_id, title, is_active, website_url, icon_url, color)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at;
