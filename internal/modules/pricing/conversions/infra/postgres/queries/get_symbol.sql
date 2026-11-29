SELECT s.id, s.code, a.code, s.currency
FROM symbols s
JOIN assets a ON a.id = s.asset_id
WHERE s.id = $1;
