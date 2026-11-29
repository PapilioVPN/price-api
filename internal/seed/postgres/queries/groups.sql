INSERT INTO source_groups (code,title,is_active) VALUES
('supplier','تأمین‌کنندگان',TRUE),('iran_market','بازار ایران',TRUE),
('global_market','بازار جهانی',TRUE),('reference','مراجع تجمیعی',TRUE)
ON CONFLICT (code) DO NOTHING;
