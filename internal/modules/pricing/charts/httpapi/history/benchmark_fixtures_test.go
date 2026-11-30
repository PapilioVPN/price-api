//go:build integration

package history_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

// Instrumentation counts the rows returned by the existing native adapter; it
// neither replaces its SQL nor changes the results consumed by chart queries.
type chartBenchmarkStore struct {
	postgres.Repository
	rows atomic.Int64
}

func (s *chartBenchmarkStore) GetAssetChartCandles(ctx context.Context, id, interval int64, input domain.Range) ([]domain.Candle, error) {
	values, err := s.Repository.GetAssetChartCandles(ctx, id, interval, input)
	s.rows.Add(int64(len(values)))
	return values, err
}
func (s *chartBenchmarkStore) GetSourceChartCandles(ctx context.Context, provider, symbol, interval int64, input domain.Range) ([]domain.Candle, error) {
	values, err := s.Repository.GetSourceChartCandles(ctx, provider, symbol, interval, input)
	s.rows.Add(int64(len(values)))
	return values, err
}

type chartBenchmarkFixture struct {
	pool               *pgxpool.Pool
	cache              *redis.Client
	sql                *testutil.QueryCounter
	redis              *testutil.RedisCounter
	store              *chartBenchmarkStore
	cfg                settings.Config
	client             *http.Client
	url, token, prefix string
	first, last        int64
	seeded             int
	codes              []string
	rows               int64
}

func newChartBenchmark(b *testing.B) *chartBenchmarkFixture {
	b.Helper()
	// Test infrastructure supplies an isolated schema and native service URLs.
	// The benchmark uses its own lifetime context after bounded fixture startup.
	_, schema, sqlCounter := testutil.Postgres(b)
	_, cache, redisCounter := testutil.Redis(b)
	data, err := os.ReadFile("../../../../../../config.example.yml")
	if err != nil {
		b.Fatal(err)
	}
	configPath := filepath.Join(b.TempDir(), "config.yml")
	if err := os.WriteFile(configPath, []byte(strings.Replace(string(data), `key: ""`, `key: benchmark-signing-key`, 1)), 0600); err != nil {
		b.Fatal(err)
	}
	cfg, err := settings.Load(configPath)
	if err != nil {
		b.Fatal(err)
	}
	poolConfig := schema.Config()
	poolConfig.MaxConns = cfg.Postgres.MaxConnections
	pool, err := pgxpool.NewWithConfig(b.Context(), poolConfig)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	fixture := &chartBenchmarkFixture{pool: pool, cache: cache, sql: sqlCounter, redis: redisCounter, cfg: cfg, prefix: "chart-bench-" + uuid.NewString()}
	fixture.store = &chartBenchmarkStore{Repository: postgres.Repository{DB: pool}}
	periods := make(map[string]services.Period, len(cfg.Charts.Periods))
	for name, period := range cfg.Charts.Periods {
		periods[name] = services.Period{Span: period.Span, Interval: period.Interval, Months: period.Months}
	}
	router := chi.NewRouter()
	history.RegisterRoutes(router, history.Handler{Query: services.Reads{Store: fixture.store, Prices: pricestore.Repository{Client: cache}, Pending: &chartredis.Buffer{Client: cache, Key: fixture.prefix + "-pending", ScanCount: cfg.Charts.BatchSize}, BaseInterval: cfg.Charts.Interval, MaxReadCandles: cfg.Charts.MaxReadCandles, Periods: periods}}, []byte(cfg.Auth.Key), cfg.Auth.PricingScope, cfg.HTTP.RequestTimeout)
	server := httptest.NewServer(router)
	b.Cleanup(server.Close)
	fixture.url = server.URL
	fixture.client = server.Client()
	fixture.client.Timeout = cfg.HTTP.WriteTimeout
	fixture.client.Transport.(*http.Transport).MaxIdleConnsPerHost = runtime.GOMAXPROCS(0)
	b.Cleanup(fixture.client.CloseIdleConnections)
	fixture.token, err = jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "chart-benchmark", "iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(2 * time.Hour).Unix(), "data": map[string]any{"scopes": map[string]uint64{cfg.Auth.PricingScope: auth.Read}}}).SignedString([]byte(cfg.Auth.Key))
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now().UTC()
	yearly := cfg.Charts.Periods["yearly"]
	fixture.first = now.Add(-yearly.Span).Truncate(yearly.Interval).Add(-cfg.Charts.Interval).UnixMilli()
	fixture.last = now.Truncate(cfg.Charts.Interval).Add(-cfg.Charts.Interval).UnixMilli()
	var version, extension string
	if err := pool.QueryRow(b.Context(), "SELECT version(),(SELECT extversion FROM pg_extension WHERE extname='timescaledb')").Scan(&version, &extension); err != nil {
		b.Fatal(err)
	}
	b.Logf("database=%s; timescaledb=%s; gomaxprocs=%d; cpus=%d; pg_pool=%d; request_timeout=%s; base_interval=%s; first_ms=%d; last_ms=%d", version, extension, runtime.GOMAXPROCS(0), runtime.NumCPU(), poolConfig.MaxConns, cfg.HTTP.RequestTimeout, cfg.Charts.Interval, fixture.first, fixture.last)
	var buffers, workMemory string
	if err := pool.QueryRow(b.Context(), "SELECT current_setting('shared_buffers'),current_setting('work_mem')").Scan(&buffers, &workMemory); err != nil {
		b.Fatal(err)
	}
	b.Logf("postgres_shared_buffers=%s; postgres_work_mem=%s", buffers, workMemory)
	b.Cleanup(func() {
		codes := fixture.codes
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if len(codes) > 0 {
				if err := cache.HDel(cleanup, key, codes...).Err(); err != nil {
					b.Error(err)
				}
			}
		}
	})
	return fixture
}

// seed grows both real hypertables with full-resolution synthetic observations.
// Weekly native set inserts bound setup work; seeding is outside measured loops.
func (f *chartBenchmarkFixture) seed(b *testing.B, series int) {
	b.Helper()
	started := time.Now()
	ctx := b.Context()
	if f.seeded == 0 {
		if _, err := f.pool.Exec(ctx, `INSERT INTO source_groups(id,title,code) VALUES(1,'Benchmark','benchmark')`); err != nil {
			b.Fatal(err)
		}
	}
	for id := f.seeded + 1; id <= series; id++ {
		code := fmt.Sprintf("%s-%d", f.prefix, id)
		if _, err := f.pool.Exec(ctx, `INSERT INTO assets(id,title,code) VALUES($1,'Benchmark',$2)`, id, code); err != nil {
			b.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO providers(id,group_id,title,code) VALUES($1,1,'Benchmark',$2)`, id, code); err != nil {
			b.Fatal(err)
		}
		if id == 1 {
			if _, err := f.pool.Exec(ctx, `INSERT INTO symbols(id,asset_id,title,code,currency) VALUES(1,1,'Benchmark','benchmark','usd')`); err != nil {
				b.Fatal(err)
			}
		}
		f.codes = append(f.codes, code)
		price := int64(9007199254740993) + int64(id)*10000
		if err := (pricestore.Repository{Client: f.cache}).Save(ctx, pricedomain.Result{RunID: "benchmark-seed", AssetID: int64(id), AssetCode: code, Status: pricedomain.StatusSuccess, Currency: "rial", CalculatedAt: time.Now().UTC(), Amounts: money.Amounts{Price: &price}}); err != nil {
			b.Fatal(err)
		}
	}
	step := f.cfg.Charts.Interval.Milliseconds()
	chunk := (7 * 24 * time.Hour).Milliseconds()
	for from := f.first; from <= f.last; from += chunk {
		to := min(from+chunk-step, f.last)
		queryCtx, cancel := context.WithTimeout(ctx, f.cfg.Postgres.MigrationTimeout)
		for _, query := range []string{
			`INSERT INTO asset_candles(asset_id,interval_seconds,timestamp,open,high,low,close,first_sample_at,last_sample_at)
 SELECT id,$1,t,p,p+20,p-20,p+1,t+1000,t+$2-1000 FROM generate_series($3::bigint,$4::bigint,$2::bigint) t
 CROSS JOIN generate_series($5::bigint,$6::bigint) id
 CROSS JOIN LATERAL (SELECT 9007199254740993::bigint+id*10000+((t-$7::bigint)/$2)%97 AS p) prices`,
			`INSERT INTO source_candles(provider_id,symbol_id,interval_seconds,timestamp,open,high,low,close,first_sample_at,last_sample_at)
 SELECT id,1,$1,t,p,p+20,p-20,p+1,t+1000,t+$2-1000 FROM generate_series($3::bigint,$4::bigint,$2::bigint) t
 CROSS JOIN generate_series($5::bigint,$6::bigint) id
 CROSS JOIN LATERAL (SELECT 9007199254740993::bigint+id*10000+((t-$7::bigint)/$2)%97 AS p) prices`,
		} {
			tag, err := f.pool.Exec(queryCtx, query, int64(f.cfg.Charts.Interval/time.Second), step, from, to, int64(f.seeded+1), int64(series), f.first)
			if err != nil {
				cancel()
				b.Fatal(err)
			}
			f.rows += tag.RowsAffected()
		}
		cancel()
	}
	f.seeded = series
	if _, err := f.pool.Exec(ctx, "ANALYZE asset_candles; ANALYZE source_candles"); err != nil {
		b.Fatal(err)
	}
	var bytes int64
	if err := f.pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&bytes); err != nil {
		b.Fatal(err)
	}
	b.Logf("series_per_table=%d; total_rows=%d; database_MiB=%.1f; seed_seconds=%.1f", series, f.rows, float64(bytes)/(1<<20), time.Since(started).Seconds())
}

func (f *chartBenchmarkFixture) explain(b *testing.B, source bool) {
	b.Helper()
	queryFile := "chart_asset.sql"
	if source {
		queryFile = "chart_source.sql"
	}
	sql, err := os.ReadFile("../../infra/postgres/queries/" + queryFile)
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now().UTC()
	period := f.cfg.Charts.Periods["yearly"]
	from := now.Add(-period.Span).Truncate(period.Interval).UnixMilli()
	args := []any{int64(1), int64(f.cfg.Charts.Interval / time.Second), from, now.UnixMilli(), int64(period.Interval / time.Second)}
	if source {
		args = append([]any{int64(1)}, args...)
	}
	var data []byte
	if err := f.pool.QueryRow(b.Context(), "EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) "+string(sql), args...).Scan(&data); err != nil {
		b.Fatal(err)
	}
	var plans []struct {
		ExecutionTime float64 `json:"Execution Time"`
		Plan          struct {
			Rows  json.Number `json:"Actual Rows"`
			Hits  int64       `json:"Shared Hit Blocks"`
			Reads int64       `json:"Shared Read Blocks"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal(data, &plans); err != nil || len(plans) != 1 {
		b.Fatal("invalid native explain", err)
	}
	b.Logf("explain_query=%s; yearly_sql_ms=%.3f; rows=%s; shared_hits=%d; shared_reads=%d", queryFile, plans[0].ExecutionTime, plans[0].Plan.Rows, plans[0].Plan.Hits, plans[0].Plan.Reads)
}
