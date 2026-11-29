-- Derived assets are event-driven and deliberately have no direct calculator job.
INSERT INTO asset_pricing_settings (asset_id,is_active,interval_ns,aggregation,group_priorities)
SELECT a.id,initial.active,initial.seconds::bigint*1000000000,initial.aggregation,initial.priorities::jsonb
FROM (VALUES
    ('gold18', TRUE, 5, 'median', '[{"GroupCode":"supplier","Priority":0},{"GroupCode":"iran_market","Priority":1},{"GroupCode":"global_market","Priority":2}]'),
    ('silver999', TRUE, 5, 'median', '[{"GroupCode":"iran_market","Priority":0},{"GroupCode":"global_market","Priority":1}]'),
    ('usd', TRUE, 5, 'median', '[{"GroupCode":"iran_market","Priority":0},{"GroupCode":"reference","Priority":1}]'),
    ('usdt', TRUE, 5, 'median', '[{"GroupCode":"iran_market","Priority":0}]')
) AS initial(asset_code,active,seconds,aggregation,priorities)
JOIN assets a ON a.code=initial.asset_code
ON CONFLICT (asset_id) DO NOTHING;
