SELECT title, code, color, icon_url
FROM assets
WHERE ($1::boolean IS NULL OR is_active=$1)
  AND ($2::boolean IS NULL OR is_hidden=$2)
ORDER BY priority, id;
