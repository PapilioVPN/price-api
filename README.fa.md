<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<h1 align="center">PapilioVPN Price API</h1>

<p align="center" lang="fa" dir="rtl">جمع‌آوری نرخ بازار، محاسبهٔ قیمت بر اساس کد دارایی و ارائهٔ قیمت جاری و نمودارهای تاریخی از HTTP. قیمت نهایی از طریق JetStream به سرویس‌های دیگر می‌رسد.</p>

<p align="center">
  <a href="README.md" lang="en"><img src="assets/flags/gb.svg" width="24" alt=""> English</a> ·
  <strong lang="fa"><img src="assets/flags/ir-lion-and-sun.svg" width="24" alt=""> فارسی</strong> ·
  <a href="README.ru.md" lang="ru"><img src="assets/flags/ru.svg" width="24" alt=""> Русский</a> ·
  <a href="README.zh-CN.md" lang="zh-CN"><img src="assets/flags/cn.svg" width="24" alt=""> 简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml/badge.svg?branch=main"></a>
</p>

<p align="center" dir="rtl">
  <a href="#quick-start">شروع سریع</a> ·
  <a href="#capabilities">قابلیت‌ها</a> ·
  <a href="#interfaces">API و رویدادها</a> ·
  <a href="#benchmarks">بنچمارک‌ها</a> ·
  <a href="#development">توسعه</a>
</p>

<div dir="rtl" lang="fa">

<a name="quick-start"></a>

## شروع سریع

بعد از انتشار نسخه، این خط را روی سرور Linux amd64 در SSH اجرا کن. نصاب در صورت نیاز Docker و Compose را نصب می‌کند، صحت بسته را بررسی می‌کند و Price API را به‌همراه TimescaleDB و Redis بالا می‌آورد.

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

<details>
<summary>نصب سریع و بدون سؤال</summary>

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f" --yes; else sudo bash "$f" --yes; fi)
```

</details>

API به‌صورت پیش‌فرض روی `127.0.0.1:8081` در دسترس است. نصاب آدرس سلامت را نشان می‌دهد و گزارش آخرین اجرا را در `/opt/papiliovpn-price-api/install.log` می‌نویسد. نصب آفلاین، Compose، باینری مستقل، دادهٔ اولیه و ارتقا در [راهنمای نصب](docs/install.md) آمده‌اند.

<a name="capabilities"></a>

## قابلیت‌ها

| بخش | قابلیت‌های Price API |
| --- | --- |
| **کاتالوگ** | کد دارایی و نماد بازار، تعریف حباب و تنظیم نمایش عمومی. |
| **منابع** | دسته‌بندی منابع، درخواست‌های HTTP قابل‌تنظیم و استخراج از JSON یا HTML. |
| **قیمت‌گذاری** | محاسبهٔ زمان‌بندی‌شده و دستی، اولویت منابع، تجمیع، تبدیل و قیمت مشتق‌شده. دلار و تتر دادهٔ اولیهٔ جدا دارند. |
| **خواندن قیمت** | قیمت جاری با کد دارایی، نمودار خطی، کندل OHLC و به‌روزرسانی زنده از WebSocket. |
| [**ارسال با Bridge**](docs/bridge/prices.v1.md) | ارسال قیمت نهایی با Go Bridge و JetStream، همراه با کد دارایی، واحد پول و زمان محاسبه. |

<a name="interfaces"></a>

## API و رویدادها

- قیمت عمومی از `GET /assets/prices` و `GET /assets/{code}/price` در دسترس است. مسیرهای `/admin` توکن امضاشدهٔ ادمین و مجوز مربوط را می‌خواهند.
- قالب پیام‌های JetStream و مسیرهای عمومی و احرازشدهٔ WebSocket در [قرارداد ارسال قیمت](docs/bridge/prices.v1.md) آمده‌اند.

<a name="benchmarks"></a>

## بنچمارک‌ها

[ورک‌فلوی بنچمارک نمودار](https://github.com/PapilioVPN/price-api/actions/workflows/benchmarks.yml) خواندن تاریخچه را با ۱، ۱۰ و ۳۰ سری اندازه می‌گیرد.

<a name="development"></a>

## توسعه

برای ساخت از Go 1.26.11 یا بالاتر استفاده کن. تست یکپارچه با Docker و Compose در محیط جدا اجرا می‌شود.

```bash
make check build
./install.sh test
./run.sh test integration
```

</div>
