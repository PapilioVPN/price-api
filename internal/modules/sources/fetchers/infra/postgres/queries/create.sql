INSERT INTO fetchers (provider_id, code, title, is_active, request, poll_interval_ns)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at;
