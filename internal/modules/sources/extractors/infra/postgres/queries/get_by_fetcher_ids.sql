SELECT id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at
FROM extractors
WHERE fetcher_id = ANY($1::bigint[]);
