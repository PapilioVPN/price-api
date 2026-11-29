SELECT p.bubble_code, p.symbol_codes, p.aggregation, p.group_priorities,
       p.created_at, p.updated_at, a.id
FROM bubble_pricing_settings p
JOIN bubbles b ON b.code = p.bubble_code AND b.is_active
JOIN assets a ON a.code = p.bubble_code AND a.is_active
WHERE p.bubble_code = ANY($1::text[])
ORDER BY p.bubble_code;
