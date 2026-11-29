#!/usr/bin/env bash
set -Eeuo pipefail
image=${1:?provide the locally built immutable image}
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
work=$(mktemp -d)
compose=(docker compose --file "$work/.local/sandbox/compose.yml" --file "$work/.local/sandbox/release.yml")
cleanup() {
    if [[ -f $work/.local/sandbox/release.yml ]]; then
        "${compose[@]}" down --volumes --remove-orphans
    fi
    rm -rf "$work"
}
trap cleanup EXIT
tar --extract --gzip --file "$PROJECT_ROOT/dist/price-api-runtime.tar.gz" --directory "$work"
cd "$work"
test -s README.md
test -s README.fa.md
test -s assets/readme/banner.svg
./install.sh sandbox "$image"
# Explicit disposable settings; no normal installation data is used.
sed -i 's/key: ""/key: package-installation-test-signing-key/' .local/sandbox/config.yml
sed -i \
    -e "s/name: papiliovpn-price-api$/name: papiliovpn-price-api-smoke-$$/" \
    -e 's/127.0.0.1:8081:8080/127.0.0.1:0:8080/' \
    .local/sandbox/compose.yml
./install.sh sandbox "$image"
test "$(docker compose --file .local/sandbox/release.yml config --images api)" = "$image"
"${compose[@]}" up --detach --wait --wait-timeout 120 postgres redis
# An unversioned conflicting table must fail migration and block API startup.
"${compose[@]}" exec -T postgres psql -U price -d price -c 'CREATE TABLE assets (marker boolean); INSERT INTO assets VALUES (true);'
if ./run.sh sandbox up; then
    printf 'API startup must fail when migration fails.\n' >&2
    exit 1
fi
test -z "$("${compose[@]}" ps --status running --quiet api)"
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc 'SELECT marker FROM assets')" = t
"${compose[@]}" exec -T postgres psql -U price -d price -c 'DROP TABLE assets;'
./run.sh sandbox up
test "$(docker inspect --format '{{.Config.Image}}' "$("${compose[@]}" ps --all --quiet api)")" = "$image"
test "$(docker inspect --format '{{.Config.Image}}' "$("${compose[@]}" ps --all --quiet migrate)")" = "$image"
"${compose[@]}" exec -T api /usr/local/bin/price-api-healthcheck
api_address=$("${compose[@]}" port api 8080)
for resource in assets assets/prices; do
    test "$(curl --silent --show-error --max-time 5 --output /dev/null --write-out '%{http_code}' "http://$api_address/$resource")" = 200
done
for resource in line candles candles/current; do
    test "$(curl --silent --show-error --max-time 5 --output /dev/null --write-out '%{http_code}' "http://$api_address/assets/MISSING/charts/$resource?type=invalid")" = 400
done
for resource in assets bubbles symbols source-groups providers fetchers extractors fetchers/active \
    pricing/settings pricing/asset-settings pricing/asset-settings/active assets/0/pricing-settings assets/batch/pricing-settings \
    pricing/conversions symbols/0/conversion symbols/batch/conversions \
    pricing/bubble-settings bubbles/codes/test/pricing-settings bubbles/batch/pricing-settings \
    pricing/derivations assets/codes/test/derivation assets/batch/derivations \
    pricing/derivations/source-assets/codes/test pricing/derivations/source-assets/batch \
    fetchers/0/extractors fetchers/batch/extractors symbols/0/extractors symbols/batch/extractors \
    providers/0/fetchers providers/batch/fetchers \
    assets/1/charts/candles assets/1/charts/line \
    providers/1/symbols/1/charts/candles providers/1/symbols/1/charts/line \
    assets/codes/test/price assets/batch/prices assets/prices \
    assets/codes/test/pricing/latest-run assets/batch/pricing/latest-runs assets/pricing/latest-runs \
    bubbles/codes/test/price bubbles/batch/prices bubbles/prices \
    bubbles/codes/test/pricing/latest-run bubbles/batch/pricing/latest-runs bubbles/pricing/latest-runs \
    symbols/codes/test/quotes symbols/batch/quotes symbols/quotes \
    fetchers/codes/test/state fetchers/batch/states fetchers/states \
    extractors/codes/test/state extractors/batch/states extractors/states \
    providers/0/login providers/batch/logins providers/0/credentials providers/batch/credentials; do
    test "$(curl --silent --show-error --max-time 5 --output /dev/null --write-out '%{http_code}' "http://$api_address/admin/$resource")" = 401
done
for method in PUT DELETE; do
    for resource in assets/codes/test/derivation assets/batch/derivations; do
        test "$(curl --silent --show-error --max-time 5 --request "$method" --output /dev/null --write-out '%{http_code}' "http://$api_address/admin/$resource")" = 401
    done
done
for resource in providers/0/login/runs fetchers/0/runs fetchers/batch/runs pricing/engine/runs pricing/charts/runs pricing/charts/compactions providers/0/fetchers/runs \
    assets/0/pricing/runs assets/batch/pricing/runs pricing/calculator/runs \
    bubbles/codes/test/pricing/runs bubbles/batch/pricing/runs pricing/bubbles/runs \
    assets/codes/test/derivation/runs assets/batch/derivations/runs pricing/derivations/runs \
    pricing/derivations/source-assets/codes/test/runs pricing/derivations/source-assets/batch/runs; do
    test "$(curl --silent --show-error --max-time 5 --request POST --output /dev/null --write-out '%{http_code}' "http://$api_address/admin/$resource")" = 401
done
# The release must have applied its schema before API readiness.
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 1 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 2 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 3 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 4 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 5 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 6 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 7 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 8 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 9 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 10 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 11 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 12 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 13 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 14 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 15 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 16 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 17 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 18 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM goose_db_version WHERE version_id = 19 AND is_applied")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM asset_prices_outbox")" = 0
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM timescaledb_information.hypertables WHERE hypertable_schema = 'public' AND hypertable_name IN ('asset_candles', 'source_candles')")" = 2
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO assets (title, code) VALUES ('Installation asset', 'INSTALLATION_ASSET');"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO pricing_settings (id, engine_enabled, engine_interval_ns, max_concurrent_fetches) VALUES (1, FALSE, 5000000000, 8);"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation, group_priorities) SELECT id, FALSE, 12000000000, 'third_quartile', jsonb_build_array(jsonb_build_object('GroupCode', 'INSTALLATION_GROUP', 'Priority', 0)) FROM assets WHERE code = 'INSTALLATION_ASSET';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO bubbles (title, code) VALUES ('Installation bubble', 'INDEPENDENT_BUBBLE');"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO bubble_pricing_settings (bubble_code, symbol_codes, aggregation, group_priorities) VALUES ('INDEPENDENT_BUBBLE', ARRAY['INSTALLATION_SYMBOL'], 'median', jsonb_build_array(jsonb_build_object('GroupCode', 'INSTALLATION_GROUP', 'Priority', 0)));"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO source_groups (title, code) VALUES ('Installation group', 'INSTALLATION_GROUP');"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO providers (group_id, title, code, credentials) SELECT id, 'Installation provider', 'INSTALLATION_PROVIDER', jsonb_build_object('Authorization', 'Bearer installation-token') FROM source_groups WHERE code = 'INSTALLATION_GROUP';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO logins (provider_id, is_active) SELECT id, FALSE FROM providers WHERE code = 'INSTALLATION_PROVIDER';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns) SELECT id, 'Installation fetcher', 'INSTALLATION_FETCHER', FALSE, jsonb_build_object('Method', 'GET', 'URL', 'https://example.invalid/quotes', 'Timeout', 1000000000), 5000000000 FROM providers WHERE code = 'INSTALLATION_PROVIDER';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO symbols (asset_id, title, code, currency) SELECT id, 'Installation symbol', 'INSTALLATION_SYMBOL', 'rial' FROM assets WHERE code = 'INSTALLATION_ASSET';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO asset_candles (asset_id, interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at) SELECT id, 60, 1800000000000, 9007199254740993, 9007199254740995, 9007199254740991, 9007199254740994, 1800000000001, 1800000055000 FROM assets WHERE code = 'INSTALLATION_ASSET';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO source_candles (provider_id, symbol_id, interval_seconds, timestamp, open, high, low, close, first_sample_at, last_sample_at) SELECT p.id, s.id, 60, 1800000000000, 100, 120, 90, 110, 1800000000001, 1800000055000 FROM providers p CROSS JOIN symbols s WHERE p.code = 'INSTALLATION_PROVIDER' AND s.code = 'INSTALLATION_SYMBOL';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO symbol_conversions (symbol_id, to_currency, multiplier, divisor, exchange_rate_code, rounding_increment) SELECT id, 'rial', '1', '4.331802', '', 1000 FROM symbols WHERE code = 'INSTALLATION_SYMBOL';"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO asset_derivations (asset_code, source_asset_code, multiplier, divisor, rounding_increment) VALUES ('INSTALLATION_DERIVED', 'INSTALLATION_ASSET', '4.331802', '1', 1000);"
"${compose[@]}" exec -T postgres psql -U price -d price -c "INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields) SELECT f.id, s.id, 'Installation extractor', 'INSTALLATION_EXTRACTOR', FALSE, 'json', jsonb_build_object('Price', jsonb_build_object('Path', '$.price', 'OnMissing', 'error')) FROM fetchers f CROSS JOIN symbols s WHERE f.code = 'INSTALLATION_FETCHER' AND s.code = 'INSTALLATION_SYMBOL';"
./run.sh sandbox migrate
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM assets WHERE code = 'INSTALLATION_ASSET'")" = 1
"${compose[@]}" exec -T postgres psql -U price -d price -c 'CREATE TABLE installation_probe (id integer PRIMARY KEY); INSERT INTO installation_probe VALUES (1);'
chart_sample=$(printf '{"ID":"installation-sample","AssetID":999,"Timestamp":%s,"Price":9007199254740993}' "$(( $(date +%s) * 1000 + 600000 ))")
test "$("${compose[@]}" exec -T redis redis-cli --raw HSET pricing:charts:pending installation-sample "$chart_sample")" = 1
before=$(sha256sum .local/sandbox/config.yml .local/sandbox/compose.yml)
./install.sh sandbox "$image"
test "$(sha256sum .local/sandbox/config.yml .local/sandbox/compose.yml)" = "$before"
./run.sh sandbox stop
./run.sh sandbox up
"${compose[@]}" exec -T api /usr/local/bin/price-api-healthcheck
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc 'SELECT id FROM installation_probe')" = 1
test "$("${compose[@]}" exec -T redis redis-cli --raw HGET pricing:charts:pending installation-sample)" = "$chart_sample"
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM pricing_settings WHERE id = 1 AND NOT engine_enabled AND engine_interval_ns = 5000000000 AND max_concurrent_fetches = 8")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM asset_pricing_settings s JOIN assets a ON a.id = s.asset_id WHERE a.code = 'INSTALLATION_ASSET' AND NOT s.is_active AND s.interval_ns = 12000000000 AND s.aggregation = 'third_quartile' AND s.group_priorities = jsonb_build_array(jsonb_build_object('GroupCode', 'INSTALLATION_GROUP', 'Priority', 0))")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM assets WHERE code = 'INSTALLATION_ASSET'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM bubbles WHERE code = 'INDEPENDENT_BUBBLE'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM bubble_pricing_settings WHERE bubble_code = 'INDEPENDENT_BUBBLE' AND symbol_codes = ARRAY['INSTALLATION_SYMBOL'] AND aggregation = 'median' AND group_priorities = jsonb_build_array(jsonb_build_object('GroupCode', 'INSTALLATION_GROUP', 'Priority', 0))")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM symbols WHERE code = 'INSTALLATION_SYMBOL'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM asset_candles c JOIN assets a ON a.id = c.asset_id WHERE a.code = 'INSTALLATION_ASSET' AND c.interval_seconds = 60 AND c.timestamp = 1800000000000 AND c.open = 9007199254740993 AND c.high = 9007199254740995 AND c.low = 9007199254740991 AND c.close = 9007199254740994 AND c.first_sample_at = 1800000000001 AND c.last_sample_at = 1800000055000")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM source_candles c JOIN providers p ON p.id = c.provider_id JOIN symbols s ON s.id = c.symbol_id WHERE p.code = 'INSTALLATION_PROVIDER' AND s.code = 'INSTALLATION_SYMBOL' AND c.interval_seconds = 60 AND c.timestamp = 1800000000000 AND c.open = 100 AND c.high = 120 AND c.low = 90 AND c.close = 110 AND c.first_sample_at = 1800000000001 AND c.last_sample_at = 1800000055000")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM symbol_conversions c JOIN symbols s ON s.id = c.symbol_id WHERE s.code = 'INSTALLATION_SYMBOL' AND c.to_currency = 'rial' AND c.multiplier = '1' AND c.divisor = '4.331802' AND c.exchange_rate_code = '' AND c.rounding_increment = 1000")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM asset_derivations WHERE asset_code = 'INSTALLATION_DERIVED' AND source_asset_code = 'INSTALLATION_ASSET' AND multiplier = '4.331802' AND divisor = '1' AND rounding_increment = 1000")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM source_groups WHERE code = 'INSTALLATION_GROUP'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM providers p JOIN source_groups g ON g.id = p.group_id WHERE p.code = 'INSTALLATION_PROVIDER' AND g.code = 'INSTALLATION_GROUP'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM logins l JOIN providers p ON p.id = l.provider_id WHERE p.code = 'INSTALLATION_PROVIDER' AND NOT l.is_active AND p.credentials ->> 'Authorization' = 'Bearer installation-token'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM fetchers f JOIN providers p ON p.id = f.provider_id WHERE p.code = 'INSTALLATION_PROVIDER' AND f.code = 'INSTALLATION_FETCHER' AND NOT f.is_active AND f.poll_interval_ns = 5000000000 AND f.request ->> 'URL' = 'https://example.invalid/quotes'")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM extractors e JOIN fetchers f ON f.id = e.fetcher_id JOIN symbols s ON s.id = e.symbol_id WHERE e.code = 'INSTALLATION_EXTRACTOR' AND f.code = 'INSTALLATION_FETCHER' AND s.code = 'INSTALLATION_SYMBOL' AND NOT e.is_active AND e.format = 'json' AND e.fields -> 'Price' ->> 'Path' = '$.price' AND e.fields -> 'Price' ->> 'OnMissing' = 'error'")" = 1
# Seeding is explicit and requires a stopped API so its caches and schedules are
# loaded from the completed transaction on restart. It never runs at installation.
if ./run.sh sandbox seed; then
    printf 'Seed must refuse an already running API.\n' >&2
    exit 1
fi
"${compose[@]}" stop api
./run.sh sandbox seed
./run.sh sandbox seed
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM assets WHERE code IN ('gold18','gold24','silver999','usd','usdt','mazane18','mazane24')")" = 7
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM providers WHERE code IN ('nobitex','nerkhara')")" = 2
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM pricing_settings WHERE id=1 AND NOT engine_enabled")" = 1
test "$("${compose[@]}" exec -T postgres psql -U price -d price -tAc "SELECT count(*) FROM providers WHERE code='INSTALLATION_PROVIDER' AND credentials->>'Authorization'='Bearer installation-token'")" = 1
# The installation smoke never calls live source providers. Full seeded mapping
# behavior is covered by native integration with recorded response fixtures.
"${compose[@]}" exec -T postgres psql -U price -d price -c 'UPDATE asset_pricing_settings SET is_active=FALSE;'
./run.sh sandbox up
"${compose[@]}" exec -T api /usr/local/bin/price-api-healthcheck
api_address=$("${compose[@]}" port api 8080)
curl --fail --silent --show-error --max-time 5 "http://$api_address/assets" | python3 -c 'import json,sys; assert any(a["code"]=="gold18" and a["color"]=="#D4A017" for a in json.load(sys.stdin)["data"])'
printf 'Runtime package installation, migrations, explicit seeding, configuration preservation, health and persistent restart passed.\n'
