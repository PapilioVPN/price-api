UPDATE extractors
SET title = $2,
    is_active = $3,
    format = $4,
    fields = $5,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at;
