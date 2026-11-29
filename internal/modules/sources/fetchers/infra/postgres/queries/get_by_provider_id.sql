SELECT id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at
FROM fetchers
WHERE provider_id = $1
ORDER BY id;
