//go:build integration

package pipelines_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/httpgateway"
	enginepg "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	engineredis "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type transportObserver struct {
	http.RoundTripper
	open, closed atomic.Int64
}
type observedBody struct {
	io.ReadCloser
	owner *transportObserver
}

func (b observedBody) Close() error {
	err := b.ReadCloser.Close()
	b.owner.open.Add(-1)
	b.owner.closed.Add(1)
	return err
}
func (o *transportObserver) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := o.RoundTripper.RoundTrip(r)
	if err == nil {
		o.open.Add(1)
		response.Body = observedBody{ReadCloser: response.Body, owner: o}
	}
	return response, err
}

// phaseStore observes entry to real native writes without replacing storage.
type phaseStore struct {
	engineredis.Repository
	t                  *testing.T
	pool               *pgxpool.Pool
	transport          *transportObserver
	single, collection atomic.Int64
}

func (s *phaseStore) released() {
	s.t.Helper()
	if s.pool.Stat().AcquiredConns() != 0 || s.transport.open.Load() != 0 {
		s.t.Error("storage started before SQL/HTTP resources were released")
	}
}
func (s *phaseStore) Save(ctx context.Context, input domain.FetcherObservation) error {
	s.released()
	s.single.Add(1)
	return s.Repository.Save(ctx, input)
}
func (s *phaseStore) SaveMany(ctx context.Context, inputs []domain.FetcherObservation) error {
	s.released()
	s.collection.Add(1)
	return s.Repository.SaveMany(ctx, inputs)
}

type fixture struct {
	ctx                    context.Context
	pool                   *pgxpool.Pool
	queries                *testutil.QueryCounter
	redis                  *testutil.RedisCounter
	store                  *phaseStore
	single                 pipelines.Single
	collection             pipelines.Collection
	prefix, symbol         string
	ids                    []int64
	providerID             int64
	calls, active, maximum atomic.Int64
	token                  atomic.Value
}

func (f *fixture) reset() {
	f.queries.Count.Store(0)
	f.redis.Reset()
}

func (f *fixture) code(i int) string      { return fmt.Sprintf("%sF%03d", f.prefix, i) }
func (f *fixture) extractor(i int) string { return fmt.Sprintf("%sE%03d", f.prefix, i) }

func setup(t *testing.T, size int, handler http.HandlerFunc) *fixture {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, client, counter := testutil.Redis(t)
	f := &fixture{ctx: ctx, pool: pool, queries: queries, redis: counter, prefix: uuid.NewString()}
	f.symbol = f.prefix + "S"
	f.token.Store("ready")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pool.Stat().AcquiredConns() != 0 {
			t.Error("HTTP retained a SQL connection")
		}
		if r.Header.Get("Authorization") != "Bearer "+f.token.Load().(string) {
			t.Error("HTTP used stale or missing credentials")
		}
		f.calls.Add(1)
		active := f.active.Add(1)
		defer f.active.Add(-1)
		for current := f.maximum.Load(); active > current; current = f.maximum.Load() {
			if f.maximum.CompareAndSwap(current, active) {
				break
			}
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	httpClient := *server.Client()
	t.Cleanup(server.Client().CloseIdleConnections)
	transport := &transportObserver{RoundTripper: httpClient.Transport}
	httpClient.Transport = transport
	f.store = &phaseStore{Repository: engineredis.Repository{Client: client}, t: t, pool: pool, transport: transport}
	executor := &execution.Executor{Gateway: httpgateway.Client{HTTP: &httpClient, MaxResponseBytes: 4096}}
	processor := &extraction.Processor{}
	configurations := enginepg.Repository{DB: pool}
	f.single = pipelines.Single{Configurations: configurations, HTTP: executor, Extraction: processor, Store: f.store}
	f.collection = pipelines.Collection{Configurations: configurations, HTTP: executor, Extraction: processor, Store: f.store}
	request := httpconfig.Request{Method: "GET", URL: server.URL, Timeout: 2 * time.Second, Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}}}
	rows, err := pool.Query(ctx, `WITH g AS (
 INSERT INTO source_groups (title,code) VALUES ('Group',$2 || 'G') RETURNING id
 ), p AS (
 INSERT INTO providers (group_id,title,code,credentials)
 SELECT id,'Provider',$2 || 'P','{"token":"ready"}'::jsonb FROM g RETURNING id
 ), a AS (
 INSERT INTO assets (title,code) VALUES ('Gold',$2 || 'A') RETURNING id
 ), s AS (
 INSERT INTO symbols (asset_id,title,code,currency) SELECT id,'Gold',$2 || 'S','rial' FROM a RETURNING id
 ), f AS (
 INSERT INTO fetchers (provider_id,title,code,request,poll_interval_ns)
 SELECT p.id,'Request',$2 || 'F' || lpad(n::text,3,'0'),
 $1::jsonb || jsonb_build_object('Query',jsonb_build_object('index',jsonb_build_array(n::text))),5000000000
 FROM p CROSS JOIN generate_series(0,$3::int - 1) AS n RETURNING id,provider_id,code
 ), e AS (
 INSERT INTO extractors (fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Quote',replace(f.code,'F','E'),'json',
 '{"Price":{"Path":"$.price","OnMissing":"error"},"BuyPrice":{"Path":"$.buy","OnMissing":"omit"},
 "SellPrice":{"Path":"$.sell","OnMissing":"market_closed"},"Fee":{"Path":"$.fee","OnMissing":"omit"}}'::jsonb
 FROM f CROSS JOIN s
 ) SELECT id,provider_id FROM f ORDER BY id`, request, f.prefix, size)
	if err != nil {
		t.Fatal(err)
	}
	f.ids, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (int64, error) {
		var id int64
		err := row.Scan(&id, &f.providerID)
		return id, err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		keys := []string{"pricing:engine:quotes:" + f.symbol}
		for i := range size {
			keys = append(keys, "pricing:engine:fetchers:"+f.code(i), "pricing:engine:extractors:"+f.extractor(i))
		}
		if err := client.Del(cleanup, keys...).Err(); err != nil {
			t.Errorf("cleanup pipeline keys: %v", err)
		}
	})
	f.reset()
	return f
}

func assertPhases(t *testing.T, f *fixture, queries int64) {
	t.Helper()
	if f.queries.Count.Load() != queries || f.redis.Single.Load() != 0 || f.redis.Pipelines.Load() != 1 || f.redis.Transactions.Load() != 1 ||
		f.store.transport.open.Load() != 0 || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("phase resources/dispatches: queries=%d redis_single=%d pipelines=%d transactions=%d open_http=%d", f.queries.Count.Load(), f.redis.Single.Load(), f.redis.Pipelines.Load(), f.redis.Transactions.Load(), f.store.transport.open.Load())
	}
}

func good(w http.ResponseWriter, _ *http.Request) {
	io.WriteString(w, `{"price":101.99,"updated":202.99,"buy":100,"sell":0,"fee":2}`)
}
