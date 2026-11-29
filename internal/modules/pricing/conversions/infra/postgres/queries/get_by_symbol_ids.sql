SELECT c.symbol_id, s.code, a.code, s.currency, c.to_currency, c.multiplier, c.divisor,
       c.exchange_rate_code, c.rounding_increment, c.created_at, c.updated_at
FROM symbol_conversions c
JOIN symbols s ON s.id = c.symbol_id
JOIN assets a ON a.id = s.asset_id
WHERE c.symbol_id = ANY($1::bigint[]);
