WITH saved AS (
    INSERT INTO symbol_conversions
        (symbol_id, to_currency, multiplier, divisor, exchange_rate_code, rounding_increment)
    VALUES ($1, $2, $3, $4, $5, $6)
    ON CONFLICT (symbol_id) DO UPDATE SET
        to_currency = EXCLUDED.to_currency,
        multiplier = EXCLUDED.multiplier,
        divisor = EXCLUDED.divisor,
        exchange_rate_code = EXCLUDED.exchange_rate_code,
        rounding_increment = EXCLUDED.rounding_increment,
        updated_at = CURRENT_TIMESTAMP
    RETURNING *
)
SELECT c.symbol_id, s.code, a.code, s.currency, c.to_currency, c.multiplier, c.divisor,
       c.exchange_rate_code, c.rounding_increment, c.created_at, c.updated_at
FROM saved c
JOIN symbols s ON s.id = c.symbol_id
JOIN assets a ON a.id = s.asset_id;
