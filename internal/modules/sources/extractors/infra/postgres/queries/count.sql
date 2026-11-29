SELECT count(*) FROM extractors
WHERE ($1::bigint IS NULL OR fetcher_id = $1)
  AND ($2::bigint IS NULL OR symbol_id = $2)
  AND ($3::text IS NULL OR strpos(lower(code), lower($3)) > 0 OR strpos(lower(title), lower($3)) > 0)
  AND ($4::boolean IS NULL OR is_active = $4);
