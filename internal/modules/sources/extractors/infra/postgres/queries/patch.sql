UPDATE extractors
SET title = CASE WHEN $2 THEN $3 ELSE title END,
    is_active = CASE WHEN $4 THEN $5 ELSE is_active END,
    format = CASE WHEN $6 THEN $7 ELSE format END,
    fields = CASE WHEN $8 THEN $9 ELSE fields END,
    updated_at = clock_timestamp()
WHERE id = $1
RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at;
