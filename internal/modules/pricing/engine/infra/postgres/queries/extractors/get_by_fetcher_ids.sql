SELECT e.id, e.fetcher_id, e.code, e.format, e.fields, e.updated_at,
       s.id, s.code, s.currency
FROM extractors AS e
JOIN symbols AS s ON s.id = e.symbol_id
WHERE e.is_active AND s.is_active
  AND e.fetcher_id = ANY($1::bigint[])
ORDER BY e.id;
