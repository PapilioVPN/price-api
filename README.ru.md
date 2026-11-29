<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<h1 align="center">PapilioVPN Price API</h1>

<p align="center" lang="ru">Сбор рыночных котировок, расчёт цен по кодам активов и выдача текущих цен и исторических графиков по HTTP. Итоговые цены передаются другим сервисам через JetStream.</p>

<p align="center">
  <a href="README.md" lang="en"><img src="assets/flags/gb.svg" width="24" alt=""> English</a> ·
  <a href="README.fa.md" lang="fa"><img src="assets/flags/ir-lion-and-sun.svg" width="24" alt=""> فارسی</a> ·
  <strong lang="ru"><img src="assets/flags/ru.svg" width="24" alt=""> Русский</strong> ·
  <a href="README.zh-CN.md" lang="zh-CN"><img src="assets/flags/cn.svg" width="24" alt=""> 简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml/badge.svg?branch=main"></a>
</p>

<p align="center">
  <a href="#quick-start">Быстрый старт</a> ·
  <a href="#capabilities">Возможности</a> ·
  <a href="#interfaces">API и события</a> ·
  <a href="#benchmarks">Бенчмарки</a> ·
  <a href="#development">Разработка</a>
</p>

<a name="quick-start"></a>

## Быстрый старт

После публикации релиза выполните эту команду по SSH на сервере Linux amd64. Установщик при необходимости настроит Docker и Compose, проверит архив релиза и запустит Price API вместе с TimescaleDB и Redis.

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

<details>
<summary>Быстрая установка без запросов</summary>

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f" --yes; else sudo bash "$f" --yes; fi)
```

</details>

По умолчанию API слушает `127.0.0.1:8081`. Установщик показывает адрес проверки состояния и записывает журнал последнего запуска в `/opt/papiliovpn-price-api/install.log`. Автономная установка, Compose, отдельные бинарные файлы, начальное заполнение и обновление описаны в [руководстве по установке](docs/install.md).

<a name="capabilities"></a>

## Возможности

| Раздел | Что поддерживает Price API |
| --- | --- |
| **Каталог** | Коды активов и рыночных инструментов, определения ценовых пузырей и настройки публичной видимости. |
| **Источники** | Группы поставщиков, настраиваемые HTTP-запросы и извлечение данных из JSON или HTML. |
| **Расчёт цен** | Расчёт по расписанию и вручную, приоритеты источников, агрегация, конвертация и производные цены. USD и USDT заданы отдельно в начальных данных. |
| **Чтение цен** | Текущие цены по коду актива, линейные графики, свечи OHLC и обновления через WebSocket. |
| [**Передача через Bridge**](docs/bridge/prices.v1.md) | Отправка итоговых цен через Go Bridge и JetStream с кодом актива, валютой и временем расчёта. |

<a name="interfaces"></a>

## API и события

- Публичные цены доступны через `GET /assets/prices` и `GET /assets/{code}/price`. Для маршрутов `/admin` нужен подписанный токен администратора с соответствующим разрешением.
- [Контракт передачи цен](docs/bridge/prices.v1.md) описывает сообщения JetStream и публичные и аутентифицированные потоки WebSocket.

<a name="benchmarks"></a>

## Бенчмарки

[Бенчмарк чтения графиков](https://github.com/PapilioVPN/price-api/actions/workflows/benchmarks.yml) измеряет чтение истории для 1, 10 и 30 рядов.

<a name="development"></a>

## Разработка

Используйте Go 1.26.11 или новее. Для изолированных интеграционных тестов нужны Docker и Compose.

```bash
make check build
./install.sh test
./run.sh test integration
```
