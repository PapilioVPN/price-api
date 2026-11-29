UPDATE fetchers
SET title = CASE WHEN $2 THEN $3 ELSE title END,
    is_active = CASE WHEN $4 THEN $5 ELSE is_active END,
    request = CASE WHEN $6 THEN $7 ELSE request END,
    poll_interval_ns = CASE WHEN $8 THEN $9 ELSE poll_interval_ns END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at;
