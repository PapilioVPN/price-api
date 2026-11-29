INSERT INTO extractors (fetcher_id, symbol_id, code, title, is_active, format, fields)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at;
