SELECT provider_id, is_active, inputs, steps, outputs, auto_login, created_at, updated_at
FROM logins
WHERE provider_id = ANY($1::bigint[]);
