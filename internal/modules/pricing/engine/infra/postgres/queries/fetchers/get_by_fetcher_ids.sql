SELECT f.id, f.provider_id, f.code, f.request, f.updated_at,
       p.code, g.code, p.credentials, l.auto_login, l.updated_at
FROM fetchers AS f
JOIN providers AS p ON p.id = f.provider_id
JOIN source_groups AS g ON g.id = p.group_id
LEFT JOIN logins AS l ON l.provider_id = p.id AND l.is_active
WHERE f.is_active AND p.is_active AND g.is_active
  AND f.id = ANY($1::bigint[])
ORDER BY f.id;
