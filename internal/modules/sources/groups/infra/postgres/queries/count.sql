SELECT count(*)
FROM source_groups
WHERE ($1::text IS NULL OR strpos(lower(code), lower($1)) > 0 OR strpos(lower(title), lower($1)) > 0)
  AND ($2::boolean IS NULL OR is_active = $2);
