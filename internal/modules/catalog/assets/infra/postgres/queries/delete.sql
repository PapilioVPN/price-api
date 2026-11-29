DELETE FROM assets WHERE id = $1
RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at, is_hidden;
