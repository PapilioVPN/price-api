INSERT INTO bubble_pricing_settings (bubble_code,symbol_codes,aggregation,group_priorities)
VALUES ('gold18',ARRAY['xau_ounce'],'median','[{"GroupCode":"global_market","Priority":0}]'::jsonb),
       ('silver999',ARRAY['xag_ounce'],'median','[{"GroupCode":"global_market","Priority":0}]'::jsonb)
ON CONFLICT (bubble_code) DO NOTHING;
