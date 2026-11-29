SELECT id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at
FROM extractors
WHERE code = ANY($1::text[]);
