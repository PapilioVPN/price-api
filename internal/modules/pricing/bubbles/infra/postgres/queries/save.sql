INSERT INTO bubble_pricing_settings (bubble_code, symbol_codes, aggregation, group_priorities)
VALUES ($1, COALESCE($2::text[], '{}'::text[]), $3, COALESCE($4::jsonb, '[]'::jsonb))
ON CONFLICT (bubble_code) DO UPDATE SET
    symbol_codes = EXCLUDED.symbol_codes,
    aggregation = EXCLUDED.aggregation,
    group_priorities = EXCLUDED.group_priorities,
    updated_at = clock_timestamp()
RETURNING bubble_code, symbol_codes, aggregation, group_priorities, created_at, updated_at;
