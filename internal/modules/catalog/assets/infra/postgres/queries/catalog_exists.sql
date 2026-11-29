SELECT EXISTS(SELECT 1 FROM assets WHERE code=$1
  AND ($2::boolean IS NULL OR is_active=$2)
  AND ($3::boolean IS NULL OR is_hidden=$3));
