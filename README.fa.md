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

## ساخت و دادهٔ اولیه

برای ساخت به Go 1.26.11 یا بالاتر و دسترسی Git به نسخهٔ مشخص Go Bridge نیاز دارید.

</div>

```sh
GOPRIVATE='github.com/PapilioVPN/*' make check build
```

<div dir="rtl">

از `config.example.yml` یک `config.yml` بسازید. PostgreSQL به‌همراه TimescaleDB،
Redis و احراز هویت را تنظیم کنید. بعد از بالا آمدن سرویس‌های زیرساختی اجرا کنید.

</div>

```sh
./bin/price-api-migrate -config config.yml
./bin/price-api-seed -config config.yml
./bin/price-api -config config.yml
```

<div dir="rtl">

Seeder دارایی‌ها، نمادها، نگاشت منابع و تنظیمات اولیه را بدون بازنویسی رکوردهای قبلی
می‌سازد. دلار و تتر جدا تعریف شده‌اند و هیچ اطلاعات ورود به منابع در seed نیست.
هنگام اجرای seeder سرویس API را متوقف نگه دارید.

`make package` بستهٔ اجرای کانتینری را می‌سازد. نصب‌کنندهٔ بسته شناسهٔ ثابت تصویر
را می‌گیرد و به‌طور پیش‌فرض روی `127.0.0.1:8081` در دسترس است. ساخت و اجرا از سورس به انتشار تصویر PapilioVPN وابسته نیست.

</div>
