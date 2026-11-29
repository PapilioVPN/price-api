UPDATE fetchers
SET title = $2,
    is_active = $3,
    request = $4,
    poll_interval_ns = $5,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at;
