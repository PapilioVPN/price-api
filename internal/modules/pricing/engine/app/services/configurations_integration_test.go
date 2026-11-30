//go:build integration

package services_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginepg "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type fixture struct {
	pool       *pgxpool.Pool
	sql        *testutil.QueryCounter
	redis      *testutil.RedisCounter
	cache      *enginestore.ConfigurationCache
	single     services.Single
	collection services.Collection
	ids        []int64
}

func setup(t *testing.T, size int) fixture {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	_, client, dispatches := testutil.Redis(t)
	store := &enginestore.ConfigurationCache{Client: client, Key: "test:configuration:" + uuid.NewString(), TTL: time.Minute}
	t.Cleanup(func() { _ = client.Del(context.Background(), store.Key).Err() })
	rows, err := pool.Query(ctx, `WITH g AS (
 INSERT INTO source_groups(title,code) VALUES('Group','G') RETURNING id
 ),p AS (
 INSERT INTO providers(group_id,title,code,credentials) SELECT id,'Provider','P','{"token":"ready"}' FROM g RETURNING id
 ),a AS (
 INSERT INTO assets(title,code) VALUES('Asset','A') RETURNING id
 ),s AS (
 INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Symbol','S','rial' FROM a RETURNING id
 ),f AS (
 INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns)
 SELECT p.id,'Fetcher','F'||n,'{"Method":"GET","URL":"https://example.invalid/quotes","Headers":{"Authorization":["Bearer {{.Credentials.token}}"]},"Timeout":1000000000}'::jsonb,5000000000
 FROM p CROSS JOIN generate_series(1,$1::int) n RETURNING id,code
 ),e AS (
 INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Extractor','E'||f.code,'json','{"Price":{"Path":"$.price","OnMissing":"error"},"Fee":{"Path":"$.fee","OnMissing":"omit"}}' FROM f CROSS JOIN s
 ) SELECT id FROM f ORDER BY id`, size)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	repo := enginepg.Repository{DB: pool}
	counter.Count.Store(0)
	dispatches.Reset()
	return fixture{pool: pool, sql: counter, redis: dispatches, cache: store, ids: ids,
		single: services.Single{Repository: repo, Cache: store}, collection: services.Collection{Repository: repo, Cache: store}}
}

func (f fixture) counts(t *testing.T, sql, reads, writes int64) {
	t.Helper()
	if f.sql.Count.Load() != sql || f.redis.Single.Load() != reads || f.redis.Transactions.Load() != writes || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("SQL=%d reads=%d writes=%d acquired=%d; want %d/%d/%d", f.sql.Count.Load(), f.redis.Single.Load(), f.redis.Transactions.Load(), f.pool.Stat().AcquiredConns(), sql, reads, writes)
	}
	f.sql.Count.Store(0)
	f.redis.Reset()
}

func TestConfigurationSingleCachesCompleteValuesAndNeverMissingRecords(t *testing.T) {
	f := setup(t, 1)
	ctx := t.Context()
	first, err := f.single.GetByFetcherID(ctx, f.ids[0])
	if err != nil || first == nil || first.Credentials["token"] != "ready" || len(first.Extractors) != 1 {
		t.Fatal("cold configuration", err)
	}
	f.counts(t, 2, 1, 1)
	hit, err := f.single.GetByFetcherID(ctx, f.ids[0])
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(hit)
	if err != nil || string(a) != string(b) {
		t.Fatal("cached configuration lost execution data", err)
	}
	f.counts(t, 0, 1, 0)
	for range 2 {
		value, err := f.single.GetByFetcherID(ctx, 999999)
		if err != nil || value != nil {
			t.Fatal("missing configuration", err)
		}
		f.counts(t, 1, 1, 0)
	}
}

func TestConfigurationCollectionBatchesColdAndMixedMisses(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f := setup(t, size)
			ctx := t.Context()
			values, err := f.collection.GetByFetcherIDs(ctx, f.ids)
			if err != nil || len(values) != size {
				t.Fatal("cold collection", err)
			}
			f.counts(t, 2, 1, 1)
			values, err = f.collection.GetByFetcherIDs(ctx, append(append([]int64{}, f.ids...), f.ids[0]))
			if err != nil || len(values) != size {
				t.Fatal("hot collection/deduplication", err)
			}
			f.counts(t, 0, 1, 0)
			if err := f.cache.Forget(ctx); err != nil {
				t.Fatal(err)
			}
			if err := f.cache.StoreMany(ctx, values[:size/2]); err != nil {
				t.Fatal(err)
			}
			f.sql.Count.Store(0)
			f.redis.Reset()
			values, err = f.collection.GetByFetcherIDs(ctx, f.ids)
			if err != nil || len(values) != size {
				t.Fatal("mixed collection", err)
			}
			for i, value := range values {
				if value.ID != f.ids[i] {
					t.Fatal("ID order changed")
				}
			}
			f.counts(t, 2, 1, 1)
			if _, err := f.collection.GetByFetcherIDs(ctx, nil); err != nil {
				t.Fatal(err)
			}
			f.counts(t, 0, 0, 0)
		})
	}
}

func TestConfigurationSelectionsCacheMembershipAndWarmScalarRecords(t *testing.T) {
	f := setup(t, 10)
	ctx := t.Context()
	reads := []func(context.Context) ([]domain.FetcherConfiguration, error){
		f.collection.GetActive,
		func(ctx context.Context) ([]domain.FetcherConfiguration, error) {
			return f.collection.GetByProviderID(ctx, 1)
		},
	}
	for _, read := range reads {
		values, err := read(ctx)
		if err != nil || len(values) != 10 {
			t.Fatal("selection", err)
		}
		f.counts(t, 2, 1, 1)
		values, err = read(ctx)
		if err != nil || len(values) != 10 {
			t.Fatal("cached selection", err)
		}
		f.counts(t, 0, 1, 0)
		if _, err := f.single.GetByFetcherID(ctx, f.ids[0]); err != nil {
			t.Fatal(err)
		}
		f.counts(t, 0, 1, 0)
	}
	for range 2 {
		values, err := f.collection.GetByProviderID(ctx, 999999)
		if err != nil || len(values) != 0 {
			t.Fatal("empty provider selection", err)
		}
	}
	f.counts(t, 1, 2, 1)
	if err := f.cache.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE providers SET is_active=false"); err != nil {
		t.Fatal(err)
	}
	f.sql.Count.Store(0)
	f.redis.Reset()
	for range 2 {
		values, err := f.collection.GetActive(ctx)
		if err != nil || len(values) != 0 {
			t.Fatal("empty active selection", err)
		}
	}
	f.counts(t, 1, 2, 1)
}

func TestConfigurationTTLIsPerFieldAndReadsDoNotExtendIt(t *testing.T) {
	f := setup(t, 2)
	ctx := t.Context()
	f.cache.TTL = 2 * time.Second
	if _, err := f.single.GetByFetcherID(ctx, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	initial, err := f.cache.Client.HPExpireTime(ctx, f.cache.Key, "fetcher:1").Result()
	if err != nil || initial[0] <= 0 {
		t.Fatal("field expiry missing", err)
	}
	f.counts(t, 2, 2, 1)
	if _, err := f.single.GetByFetcherID(ctx, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	after, err := f.cache.Client.HPExpireTime(ctx, f.cache.Key, "fetcher:1").Result()
	if err != nil || after[0] != initial[0] {
		t.Fatal("cache hit extended TTL", err)
	}
	f.counts(t, 0, 2, 0)
	f.cache.TTL = time.Minute
	if _, err := f.single.GetByFetcherID(ctx, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	f.counts(t, 2, 1, 1)
	time.Sleep(2100 * time.Millisecond)
	if _, err := f.single.GetByFetcherID(ctx, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	f.counts(t, 0, 1, 0)
	if _, err := f.single.GetByFetcherID(ctx, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	f.counts(t, 2, 1, 1)
}

func TestConfigurationCacheFailuresFallBackWithoutCachingSQLFailures(t *testing.T) {
	f := setup(t, 1)
	ctx := t.Context()
	if err := f.cache.Client.Set(ctx, f.cache.Key, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	f.redis.Reset()
	value, err := f.single.GetByFetcherID(ctx, f.ids[0])
	if err != nil || value == nil {
		t.Fatal("cache failure hid authoritative configuration", err)
	}
	f.counts(t, 2, 1, 1)
	if err := f.cache.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE fetchers RENAME TO unavailable_fetchers"); err != nil {
		t.Fatal(err)
	}
	f.sql.Count.Store(0)
	f.redis.Reset()
	if _, err := f.single.GetByFetcherID(ctx, f.ids[0]); err == nil {
		t.Fatal("SQL failure hidden")
	}
	f.counts(t, 1, 1, 0)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.single.GetByFetcherID(canceled, f.ids[0]); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if _, err := f.collection.GetByFetcherIDs(canceled, f.ids); !errors.Is(err, context.Canceled) {
		t.Fatal("set cancellation lost", err)
	}
	f.counts(t, 0, 0, 0)
}
