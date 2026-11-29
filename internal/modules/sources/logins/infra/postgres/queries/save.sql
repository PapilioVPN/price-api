INSERT INTO logins (provider_id, is_active, inputs, steps, outputs, auto_login)
VALUES ($1, $2, COALESCE($3::jsonb, '{}'), COALESCE($4::jsonb, '[]'), COALESCE($5::jsonb, '{}'), $6)
ON CONFLICT (provider_id) DO UPDATE
SET is_active = EXCLUDED.is_active,
    inputs = EXCLUDED.inputs,
    steps = EXCLUDED.steps,
    outputs = EXCLUDED.outputs,
    auto_login = EXCLUDED.auto_login,
    updated_at = clock_timestamp()
RETURNING provider_id, is_active, inputs, steps, outputs, auto_login, created_at, updated_at;
