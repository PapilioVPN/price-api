SELECT asset_code, source_asset_code, multiplier, divisor, rounding_increment, created_at, updated_at
FROM asset_derivations
WHERE source_asset_code = ANY($1::text[]);
