SELECT id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at
FROM fetchers
WHERE code = ANY($1::text[]);
