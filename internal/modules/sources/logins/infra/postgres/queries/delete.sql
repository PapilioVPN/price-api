DELETE FROM logins
WHERE provider_id = $1
RETURNING provider_id, is_active, inputs, steps, outputs, auto_login, created_at, updated_at;
