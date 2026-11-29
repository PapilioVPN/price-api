DELETE FROM fetchers WHERE id = $1
RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at;
