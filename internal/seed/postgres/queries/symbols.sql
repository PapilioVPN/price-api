INSERT INTO symbols (code,title,asset_id,currency,description,color,priority,is_active)
SELECT initial.code,initial.title,a.id,initial.currency,initial.description,initial.color,initial.priority,TRUE
FROM (VALUES
    ('gold18_gram', 'طلای ۱۸ عیار، گرم به ریال', 'gold18', 'rial', NULL, '#D4A017', 0),
    ('gold18_gram_toman', 'طلای ۱۸ عیار، گرم به تومان', 'gold18', 'rial', NULL, '#D4A017', 10),
    ('gold18_gram_1000rial', 'طلای ۱۸ عیار، گرم به هزار ریال', 'gold18', 'rial', NULL, '#D4A017', 20),
    ('gold18_gram_10000rial', 'طلای ۱۸ عیار، گرم به هزار تومان', 'gold18', 'rial', NULL, '#D4A017', 30),
    ('gold18_mazane', 'مظنه مرجع آبشده به ریال', 'gold18', 'rial', NULL, '#D4A017', 40),
    ('gold18_mazane_toman', 'مظنه مرجع آبشده به تومان', 'gold18', 'rial', NULL, '#D4A017', 50),
    ('silver_gram', 'نقره ۹۹۹، گرم به ریال', 'silver999', 'rial', NULL, '#94A3B8', 60),
    ('silver_gram_1000rial', 'نقره ۹۹۹، گرم به هزار ریال', 'silver999', 'rial', NULL, '#94A3B8', 70),
    ('silver_gram_10000rial', 'نقره ۹۹۹، گرم به هزار تومان', 'silver999', 'rial', NULL, '#94A3B8', 80),
    ('xau_ounce', 'انس جهانی طلا به دلار', 'gold18', 'usd', 'Whole USD per troy ounce; multiplier includes dollars-to-cents and 750 purity.', '#D4A017', 90),
    ('xag_ounce', 'انس جهانی نقره به دلار', 'silver999', 'usd', 'Whole USD per troy ounce; multiplier includes dollars-to-cents and 999 purity.', '#94A3B8', 100),
    ('usd_rial', 'دلار آمریکا به ریال', 'usd', 'rial', NULL, '#16A34A', 110),
    ('usd_toman', 'دلار آمریکا به تومان', 'usd', 'rial', NULL, '#16A34A', 120),
    ('usdt_rial', 'تتر به ریال', 'usdt', 'rial', NULL, '#26A17B', 130),
    ('usdt_toman', 'تتر به تومان', 'usdt', 'rial', NULL, '#26A17B', 140),
    ('melted_gold_cash_present_mazane', 'مظنه آبشده نقد حاضر', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 150),
    ('melted_gold_cash_tomorrow_mazane', 'مظنه آبشده نقد فردا', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 160),
    ('melted_gold_cash_day_after_tomorrow_mazane', 'مظنه آبشده نقد پسفردا', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 170),
    ('melted_gold_cash_day_3_mazane', 'مظنه آبشده نقد 3 روز بعد', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 180),
    ('melted_gold_cash_day_4_mazane', 'مظنه آبشده نقد 4 روز بعد', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 190),
    ('melted_gold_cash_day_5_mazane', 'مظنه آبشده نقد 5 روز بعد', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 200),
    ('melted_gold_cash_day_6_mazane', 'مظنه آبشده نقد 6 روز بعد', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 210),
    ('melted_gold_official_mazane', 'مظنه آبشده رسمی', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 220),
    ('melted_gold_pos_settlement_mazane', 'مظنه آبشده تسویه پوز', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 230),
    ('melted_gold_cash_small_lot_tomorrow_mazane', 'مظنه آبشده نقد خرده فردا', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 240),
    ('melted_gold_cash_kilo_tomorrow_mazane', 'مظنه آبشده نقد کیلو فردا', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 250),
    ('melted_gold_mazane', 'مظنه آبشده', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 260),
    ('scrap_gold_mazane', 'مظنه طلای متفرقه', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 270),
    ('melted_gold_delivery_mazane', 'مظنه آبشده تحویل', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 280),
    ('melted_gold_delivery_yazd_mazane', 'مظنه آبشده تحویل یزد', 'gold18', 'rial', 'Raw provider unit: toman per mazane; normalized to rial per 750 gram. Relative settlement, never weekday names.', '#D4A017', 290),
    ('melted_gold_gram_toman', 'آبشده، گرم طلای ۱۸ به تومان', 'gold18', 'rial', NULL, '#D4A017', 300)
) AS initial(code,title,asset_code,currency,description,color,priority)
JOIN assets a ON a.code=initial.asset_code
ON CONFLICT (code) DO NOTHING;
