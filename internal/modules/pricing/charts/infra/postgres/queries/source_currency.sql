SELECT s.currency FROM symbols s
WHERE s.id=$2 AND EXISTS (SELECT 1 FROM providers WHERE id=$1);
