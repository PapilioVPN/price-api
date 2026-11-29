-- Unit conversion is editable configuration, not provider-specific Go logic.
INSERT INTO symbol_conversions (symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
SELECT s.id,'rial',initial.multiplier,initial.divisor,initial.rate,initial.rounding
FROM (VALUES
    ('gold18_gram', 'gold18', '1', '1', '', 100),
    ('gold18_gram_toman', 'gold18', '10', '1', '', 100),
    ('gold18_gram_1000rial', 'gold18', '1000', '1', '', 100),
    ('gold18_gram_10000rial', 'gold18', '10000', '1', '', 100),
    ('gold18_mazane', 'gold18', '1', '4.331802', '', 100),
    ('gold18_mazane_toman', 'gold18', '10', '4.331802', '', 100),
    ('silver_gram', 'silver999', '1', '1', '', 100),
    ('silver_gram_1000rial', 'silver999', '1000', '1', '', 100),
    ('silver_gram_10000rial', 'silver999', '10000', '1', '', 100),
    ('xau_ounce', 'gold18', '75', '31.1034768', 'usd', 100),
    ('xag_ounce', 'silver999', '99.9', '31.1034768', 'usd', 100),
    ('usd_rial', 'usd', '1', '1', '', 1),
    ('usd_toman', 'usd', '10', '1', '', 1),
    ('usdt_rial', 'usdt', '1', '1', '', 1),
    ('usdt_toman', 'usdt', '10', '1', '', 1),
    ('melted_gold_cash_present_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_tomorrow_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_day_after_tomorrow_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_day_3_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_day_4_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_day_5_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_day_6_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_official_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_pos_settlement_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_small_lot_tomorrow_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_cash_kilo_tomorrow_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_mazane', 'gold18', '10', '4.331802', '', 100),
    ('scrap_gold_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_delivery_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_delivery_yazd_mazane', 'gold18', '10', '4.331802', '', 100),
    ('melted_gold_gram_toman', 'gold18', '10', '1', '', 100)
) AS initial(symbol_code,asset_code,multiplier,divisor,rate,rounding)
JOIN symbols s ON s.code=initial.symbol_code
JOIN assets a ON a.id=s.asset_id AND a.code=initial.asset_code
ON CONFLICT (symbol_id) DO NOTHING;
