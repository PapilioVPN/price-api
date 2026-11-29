DELETE FROM bubble_pricing_settings
WHERE bubble_code = $1
RETURNING bubble_code, symbol_codes, aggregation, group_priorities, created_at, updated_at;
