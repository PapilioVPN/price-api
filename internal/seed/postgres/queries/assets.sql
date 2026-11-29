-- Additive defaults: never replace user titles, colors, activity or visibility.
INSERT INTO assets (code,title,color,priority,is_active,is_hidden)
SELECT code,title,color,priority,TRUE,FALSE FROM (VALUES
    ('gold18', 'طلای ۱۸ عیار', '#D4A017', 10),
    ('gold24', 'طلای ۲۴ عیار (۹۹۵)', '#F0C75E', 20),
    ('silver999', 'نقره ۹۹۹', '#94A3B8', 30),
    ('usd', 'دلار آمریکا', '#16A34A', 40),
    ('usdt', 'تتر', '#26A17B', 50),
    ('mazane18', 'مظنه طلای ۱۸ عیار', '#B7791F', 60),
    ('mazane24', 'مظنه طلای ۲۴ عیار', '#E9B44C', 70)
) AS initial(code,title,color,priority)
ON CONFLICT (code) DO NOTHING;
