SELECT id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at
FROM providers
WHERE group_id = ANY($1::bigint[]);
