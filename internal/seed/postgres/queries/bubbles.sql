INSERT INTO bubbles (code,title,color,priority,is_active)
VALUES ('gold18','حباب طلای ۱۸ عیار','#D97706',10,TRUE),
       ('silver999','حباب نقره ۹۹۹','#64748B',20,TRUE)
ON CONFLICT (code) DO NOTHING;
