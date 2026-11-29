SELECT bubble_code, symbol_codes, aggregation, group_priorities, created_at, updated_at
FROM bubble_pricing_settings
WHERE bubble_code = ANY($1::text[]);
