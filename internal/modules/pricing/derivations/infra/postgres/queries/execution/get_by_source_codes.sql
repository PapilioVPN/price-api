SELECT a.id, d.asset_code, d.source_asset_code, d.multiplier, d.divisor,
       d.rounding_increment, d.created_at, d.updated_at
FROM asset_derivations d
JOIN assets a ON a.code = d.asset_code AND a.is_active
JOIN assets s ON s.code = d.source_asset_code AND s.is_active
WHERE d.source_asset_code = ANY($1::text[])
ORDER BY d.asset_code;
