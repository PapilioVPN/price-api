<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>فارسی</strong>
</p>

<div dir="rtl">

# سرویس قیمت PapilioVPN

سرویس مستقل Go برای جمع‌آوری نرخ منابع، محاسبهٔ قیمت نهایی بر اساس کد دارایی
و ارائهٔ قیمت روز و نمودارهای تاریخی. کاتالوگ، تنظیمات منابع، زمان‌بندی، مایگریشن‌های
PostgreSQL و داده‌های Redis متعلق به همین سرویس‌اند.

قیمت نهایی می‌تواند با [Go Bridge](https://github.com/PapilioVPN/go-bridge) روی JetStream
به سرویس‌های دیگر PapilioVPN برسد. [قرارداد نسخه‌دار قیمت](docs/bridge/prices.v1.md)
فرمت و واحد مقادیر را مشخص می‌کند.

## نصب سریع

پس از انتشار نسخه، روی سرور Linux amd64 این دستور را اجرا کنید.

</div>

```sh
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

<div dir="rtl">

برای نصب بدون پرسش از `--yes` استفاده کنید. نصب آفلاین، Compose دستی، اجرای
باینری، seed و ارتقا در [راهنمای نصب](docs/install.md) آمده‌اند. برای ساخت از سورس
با Go 1.26.11 یا بالاتر دستور `make check build` را اجرا کنید.

</div>
