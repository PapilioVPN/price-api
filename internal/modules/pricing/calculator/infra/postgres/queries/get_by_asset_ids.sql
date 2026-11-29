SELECT a.id, a.code, p.is_active, p.aggregation, p.group_priorities
FROM assets a
JOIN asset_pricing_settings p ON p.asset_id = a.id
WHERE a.is_active AND a.id = ANY($1::bigint[])
ORDER BY a.id;
