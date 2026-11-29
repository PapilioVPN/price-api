DELETE FROM providers WHERE id = $1
RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at;
