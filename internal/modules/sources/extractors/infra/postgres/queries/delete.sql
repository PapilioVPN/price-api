DELETE FROM extractors WHERE id = $1
RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at;
