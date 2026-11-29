DELETE FROM asset_derivations
WHERE asset_code = ANY($1::text[])
RETURNING asset_code, source_asset_code, multiplier, divisor, rounding_increment, created_at, updated_at;
