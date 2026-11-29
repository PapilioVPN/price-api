SELECT a.code, s.id, s.code, s.currency,
       c.to_currency, c.multiplier, c.divisor, c.exchange_rate_code,
       c.rounding_increment, c.created_at, c.updated_at,
       e.code, e.fetcher_code, e.provider_code, e.group_code
FROM assets a
JOIN bubble_pricing_settings p ON p.bubble_code = a.code
JOIN symbols s ON s.asset_id = a.id AND s.is_active AND s.code = ANY(p.symbol_codes)
LEFT JOIN symbol_conversions c ON c.symbol_id = s.id
LEFT JOIN (
    SELECT e.symbol_id, e.code, f.code AS fetcher_code,
           p.code AS provider_code, g.code AS group_code
    FROM extractors e
    JOIN fetchers f ON f.id = e.fetcher_id AND f.is_active
    JOIN providers p ON p.id = f.provider_id AND p.is_active
    JOIN source_groups g ON g.id = p.group_id AND g.is_active
    WHERE e.is_active
) e ON e.symbol_id = s.id
WHERE a.code = ANY($1::text[])
ORDER BY a.code, s.id, e.code;
