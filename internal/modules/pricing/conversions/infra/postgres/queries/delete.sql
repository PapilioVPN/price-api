WITH removed AS (
    DELETE FROM symbol_conversions WHERE symbol_id = $1 RETURNING *
)
SELECT c.symbol_id, s.code, a.code, s.currency, c.to_currency, c.multiplier, c.divisor,
       c.exchange_rate_code, c.rounding_increment, c.created_at, c.updated_at
FROM removed c
JOIN symbols s ON s.id = c.symbol_id
JOIN assets a ON a.id = s.asset_id;
