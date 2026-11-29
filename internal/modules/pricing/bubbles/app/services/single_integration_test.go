//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	bubblestore "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	symbolstore "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func single(db postgres.DB) services.Single {
	return services.Single{Repository: postgres.Repository{DB: db}, Bubbles: bubblestore.Repository{DB: db},
		Assets: assetstore.Repository{DB: db}, Symbols: symbolstore.Repository{DB: db}, Groups: groupstore.Repository{DB: db}}
}

func setup(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, domain.Configuration) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active) VALUES('Gold','GOLD',FALSE),('Other','OTHER',TRUE);
		INSERT INTO bubbles(title,code,is_active) VALUES('Bubble','GOLD',FALSE),('Independent','INDEPENDENT',FALSE);
		INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Other symbol','OTHER_SYMBOL','rial' FROM assets WHERE code='OTHER'`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `WITH g AS (
		INSERT INTO source_groups(title,code,is_active) SELECT 'Group','G'||lpad(n::text,3,'0'),FALSE FROM generate_series(1,$1::int) n
	), s AS (
		INSERT INTO symbols(asset_id,title,code,currency,is_active)
		SELECT a.id,'Symbol','X'||lpad(n::text,3,'0'),'usd',FALSE FROM assets a CROSS JOIN generate_series(1,$1::int) n
		WHERE a.code='GOLD' RETURNING code
	) SELECT code FROM s ORDER BY code DESC`, size)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	input := domain.Configuration{SymbolCodes: codes, Aggregation: settingsdomain.AggregationMedian}
	for i := range size {
		input.GroupPriorities = append(input.GroupPriorities, settingsdomain.GroupPriority{GroupCode: fmt.Sprintf("G%03d", size-i), Priority: int32(i / 2)})
	}
	counter.Count.Store(0)
	return ctx, pool, counter, input
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
	counter.Count.Store(0)
}

func TestBubblePricingServicesSaveUsesFixedSetReadsAndPreservesPolicy(t *testing.T) {
	ctx, pool, counter, input := setup(t, 100)
	service := single(pool)
	for _, size := range []int{1, 10, 100} {
		selection := input
		selection.SymbolCodes, selection.GroupPriorities = input.SymbolCodes[:size], input.GroupPriorities[:size]
		saved, err := service.Save(ctx, "GOLD", selection)
		if err != nil || saved.BubbleCode != "GOLD" || saved.CreatedAt.IsZero() ||
			!reflect.DeepEqual(saved.SymbolCodes, selection.SymbolCodes) || !reflect.DeepEqual(saved.GroupPriorities, selection.GroupPriorities) {
			t.Fatal("save changed reference selection or excluded inactive definitions", saved, err)
		}
		queries(t, pool, counter, 5)
		if got, err := service.GetByCode(ctx, "GOLD"); err != nil || !reflect.DeepEqual(got, saved) {
			t.Fatal("saved settings read", got, err)
		}
		queries(t, pool, counter, 1)
	}
	for _, aggregation := range []settingsdomain.Aggregation{settingsdomain.AggregationMean, settingsdomain.AggregationMin,
		settingsdomain.AggregationMax, settingsdomain.AggregationFirstQuartile, settingsdomain.AggregationThirdQuartile} {
		input.Aggregation = aggregation
		if saved, err := service.Save(ctx, "GOLD", input); err != nil || saved.Aggregation != aggregation {
			t.Fatal("supported aggregation rejected", saved, err)
		}
		queries(t, pool, counter, 5)
	}
}

func TestBubblePricingServicesRejectMissingAndUnrelatedReferencesWithoutWriting(t *testing.T) {
	ctx, pool, counter, input := setup(t, 1)
	service := single(pool)
	saved, err := service.Save(ctx, "GOLD", input)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		code    string
		change  func(*domain.Configuration)
		want    error
		queries int64
	}{
		{"bubble exact code", "gold", func(*domain.Configuration) {}, domain.ErrBubbleNotFound, 1},
		{"asset", "INDEPENDENT", func(*domain.Configuration) {}, domain.ErrAssetNotFound, 2},
		{"symbol exact code", "GOLD", func(v *domain.Configuration) { v.SymbolCodes = []string{"x001"} }, domain.ErrSymbolNotFound, 3},
		{"symbol ownership", "GOLD", func(v *domain.Configuration) { v.SymbolCodes = []string{"OTHER_SYMBOL"} }, domain.ErrInvalidInput, 3},
		{"group exact code", "GOLD", func(v *domain.Configuration) { v.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "g001"}} }, domain.ErrGroupNotFound, 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			attempt := input
			test.change(&attempt)
			counter.Count.Store(0)
			if _, err := service.Save(ctx, test.code, attempt); !errors.Is(err, test.want) {
				t.Fatal("invalid reference accepted", err)
			}
			queries(t, pool, counter, test.queries)
			if current, err := service.GetByCode(ctx, "GOLD"); err != nil || !reflect.DeepEqual(current, saved) {
				t.Fatal("rejected replacement changed saved settings", current, err)
			}
			queries(t, pool, counter, 1)
		})
	}
}

func TestBubblePricingServicesEmptySelectionAndIndependentCleanup(t *testing.T) {
	ctx, pool, counter, input := setup(t, 1)
	service := single(pool)
	if _, err := service.Save(ctx, "GOLD", input); err != nil {
		t.Fatal(err)
	}
	empty := domain.Configuration{Aggregation: settingsdomain.AggregationMedian}
	for _, code := range []string{"GOLD", "INDEPENDENT"} {
		counter.Count.Store(0)
		cleared, err := service.Save(ctx, code, empty)
		if err != nil || cleared.SymbolCodes == nil || len(cleared.SymbolCodes) != 0 || cleared.GroupPriorities == nil || len(cleared.GroupPriorities) != 0 {
			t.Fatal("empty selection not retained", cleared, err)
		}
		queries(t, pool, counter, 2)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets; DELETE FROM bubbles; DELETE FROM source_groups"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if _, err := service.GetByCode(ctx, "GOLD"); err != nil {
		t.Fatal("independent read", err)
	}
	queries(t, pool, counter, 1)
	if removed, err := service.Delete(ctx, "GOLD"); err != nil || removed.BubbleCode != "GOLD" {
		t.Fatal("independent delete", removed, err)
	}
	queries(t, pool, counter, 1)
	if _, err := service.GetByCode(ctx, "GOLD"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing read", err)
	}
	queries(t, pool, counter, 1)
	if _, err := service.Delete(ctx, "GOLD"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing delete", err)
	}
	queries(t, pool, counter, 1)
}

func TestBubblePricingServicesHonorCallerTransactionsAndNativeFailures(t *testing.T) {
	ctx, pool, counter, input := setup(t, 1)
	abort := errors.New("abort")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := single(tx).Save(ctx, "GOLD", input); err != nil {
				return err
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatal("save transaction", err)
		}
		got, err := (postgres.Repository{DB: pool}).GetByCode(ctx, "GOLD")
		if err != nil || rollback && got != nil || !rollback && got == nil {
			t.Fatal("service completed caller transaction", got, err)
		}
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := single(tx).Delete(ctx, "GOLD"); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	for _, table := range []string{"bubbles", "assets", "symbols", "source_groups", "bubble_pricing_settings"} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "ALTER TABLE "+pgx.Identifier{table}.Sanitize()+" RENAME TO unavailable"); err != nil {
				return err
			}
			var native *pgconn.PgError
			if _, err := single(tx).Save(ctx, "GOLD", input); !errors.As(err, &native) || native.Code != "42P01" {
				t.Fatal("lookup/write failure lost native cause", table, err)
			}
			return abort
		})
		if !errors.Is(err, abort) {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	service := single(pool)
	if _, err := service.Save(canceled, "GOLD", input); !errors.Is(err, context.Canceled) {
		t.Fatal("save cancellation lost", err)
	}
	if _, err := service.GetByCode(canceled, "GOLD"); !errors.Is(err, context.Canceled) {
		t.Fatal("read cancellation lost", err)
	}
	if _, err := service.Delete(canceled, "GOLD"); !errors.Is(err, context.Canceled) {
		t.Fatal("delete cancellation lost", err)
	}
	counter.Count.Store(0)
	if _, err := service.GetByCode(ctx, "GOLD"); err != nil {
		t.Fatal("rollback/canceled delete lost settings", err)
	}
	queries(t, pool, counter, 1)
}
