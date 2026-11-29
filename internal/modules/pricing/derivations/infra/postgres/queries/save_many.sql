INSERT INTO asset_derivations (asset_code, source_asset_code, multiplier, divisor, rounding_increment)
SELECT asset_code, source_asset_code, multiplier, divisor, rounding_increment
FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::bigint[])
    AS input(asset_code, source_asset_code, multiplier, divisor, rounding_increment)
ON CONFLICT (asset_code) DO UPDATE SET
    source_asset_code = EXCLUDED.source_asset_code,
    multiplier = EXCLUDED.multiplier,
    divisor = EXCLUDED.divisor,
    rounding_increment = EXCLUDED.rounding_increment,
    updated_at = clock_timestamp()
RETURNING asset_code, source_asset_code, multiplier, divisor, rounding_increment, created_at, updated_at;
