-- Verified 2026-11-18. Suppliers need operator-owned credentials. Hanzaei
-- has no public HTTP mapping. Meligold/Noghresea currently redirect in a loop.
-- GoldPrice.dev is delayed/quota-limited; NerkhAra requires visible attribution.
-- Those definitions remain available but inactive until explicitly configured.
INSERT INTO providers (code,title,group_id,website_url,color,is_active)
SELECT initial.code,initial.title,g.id,initial.website,initial.color,initial.active
FROM (VALUES
    ('talaland', 'طلالند', 'supplier', 'https://talaland.net', '#9E2B5A', FALSE),
    ('hanzaei', 'حنزایی', 'supplier', 'https://hanzaei.com', '#1F7A8C', FALSE),
    ('mirrokni', 'میرکنی', 'supplier', 'https://mirrokni.ir', '#DB9416', FALSE),
    ('noghresea', 'نقره‌سی', 'iran_market', 'https://noghresea.ir', '#94A3B8', FALSE),
    ('digikala', 'دیجی‌کالا', 'iran_market', 'https://www.digikala.com', '#EF4056', TRUE),
    ('taline', 'طلاین', 'iran_market', 'https://tlyn.ir', '#0E7490', TRUE),
    ('goldika', 'گلدیکا', 'iran_market', 'https://goldika.ir', '#6D28D9', TRUE),
    ('meligold', 'ملی‌گلد', 'iran_market', 'https://melligold.com', '#BE185D', FALSE),
    ('miligold', 'میلی‌گلد', 'iran_market', 'https://milli.gold', '#A16207', TRUE),
    ('technogold', 'تکنوگلد', 'iran_market', 'https://technogold.gold', '#059669', TRUE),
    ('wallgold', 'وال‌گلد', 'iran_market', 'https://wallgold.ir', '#0369A1', TRUE),
    ('talasea', 'طلاسی', 'iran_market', 'https://talasea.ir', '#7C3AED', TRUE),
    ('tgju', 'شبکه اطلاع‌رسانی طلا و ارز', 'iran_market', 'https://www.tgju.org', '#B45309', TRUE),
    ('alanchand', 'الان چند', 'iran_market', 'https://alanchand.com', '#0F766E', TRUE),
    ('wallex', 'والکس', 'iran_market', 'https://wallex.ir', '#2563EB', TRUE),
    ('estjt', 'اتحادیه طلا و جواهر تهران', 'iran_market', 'https://www.estjt.ir', '#A16207', TRUE),
    ('gold_api', 'Gold-API', 'global_market', 'https://gold-api.com', '#D4A017', TRUE),
    ('goldprice_dev', 'GoldPrice.dev', 'global_market', 'https://goldprice.dev', '#B7791F', FALSE),
    ('nobitex', 'نوبیتکس', 'iran_market', 'https://nobitex.ir', '#784ED1', TRUE),
    ('nerkhara', 'نرخ‌آرا', 'reference', 'https://nerkhara.com', '#0891B2', FALSE)
) AS initial(code,title,group_code,website,color,active)
JOIN source_groups g ON g.code=initial.group_code
ON CONFLICT (code) DO NOTHING;
