INSERT INTO asset_derivations (asset_code, source_asset_code, multiplier, divisor, rounding_increment)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (asset_code) DO UPDATE SET
    source_asset_code = EXCLUDED.source_asset_code,
    multiplier = EXCLUDED.multiplier,
    divisor = EXCLUDED.divisor,
    rounding_increment = EXCLUDED.rounding_increment,
    updated_at = clock_timestamp()
RETURNING asset_code, source_asset_code, multiplier, divisor, rounding_increment, created_at, updated_at;
