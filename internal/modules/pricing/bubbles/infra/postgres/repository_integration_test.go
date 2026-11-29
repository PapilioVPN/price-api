//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func configuration(code string) domain.Settings {
	return domain.Settings{BubbleCode: code, SymbolCodes: []string{"XAU", "XAU/alternate"},
		Aggregation:     settingsdomain.AggregationMedian,
		GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "world", Priority: 0}, {GroupCode: "backup", Priority: 3}}}
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
	counter.Count.Store(0)
}

func TestBubbleSettingsRepositoryLifecycle(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	if got, err := repo.GetByCode(ctx, "طلا/۱۸ +"); err != nil || got != nil {
		t.Fatal("missing settings", got, err)
	}
	queries(t, pool, counter, 1)
	input := configuration("طلا/۱۸ +")
	input.CreatedAt, input.UpdatedAt = time.Unix(1, 0), time.Unix(1, 0)
	saved, err := repo.Save(ctx, input)
	if err != nil || saved.CreatedAt.IsZero() || saved.CreatedAt.Equal(input.CreatedAt) ||
		!reflect.DeepEqual(saved.SymbolCodes, input.SymbolCodes) || !reflect.DeepEqual(saved.GroupPriorities, input.GroupPriorities) {
		t.Fatal("complete save", saved, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.GetByCode(ctx, input.BubbleCode); err != nil || !reflect.DeepEqual(got, &saved) {
		t.Fatal("exact read", got, err)
	}
	queries(t, pool, counter, 1)
	input.SymbolCodes = []string{"replacement"}
	input.Aggregation = settingsdomain.AggregationMax
	input.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "new", Priority: 0}}
	replaced, err := repo.Save(ctx, input)
	if err != nil || !replaced.CreatedAt.Equal(saved.CreatedAt) || !replaced.UpdatedAt.After(saved.UpdatedAt) ||
		!reflect.DeepEqual(replaced.SymbolCodes, input.SymbolCodes) || replaced.Aggregation != input.Aggregation ||
		!reflect.DeepEqual(replaced.GroupPriorities, input.GroupPriorities) {
		t.Fatal("replacement or timestamp ownership", replaced, err)
	}
	queries(t, pool, counter, 1)
	input.SymbolCodes, input.GroupPriorities = nil, nil
	cleared, err := repo.Save(ctx, input)
	if err != nil || cleared.SymbolCodes == nil || len(cleared.SymbolCodes) != 0 || cleared.GroupPriorities == nil || len(cleared.GroupPriorities) != 0 {
		t.Fatal("nil must clear to explicit empty lists", cleared, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.Delete(ctx, input.BubbleCode); err != nil || !reflect.DeepEqual(got, &cleared) {
		t.Fatal("delete", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.Delete(ctx, input.BubbleCode); err != nil || got != nil {
		t.Fatal("repeat delete", got, err)
	}
	queries(t, pool, counter, 1)
}

func TestBubbleSettingsRepositoryNativeSetsAndExactCodes(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	rows, err := pool.Query(ctx, `INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		SELECT 'B'||lpad(n::text,3,'0'),ARRAY['XAU','XAU_ALT'],'median',
		'[{"GroupCode":"WORLD","Priority":0}]'::jsonb FROM generate_series(1,123) n RETURNING bubble_code`)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.Repository{DB: pool}
	counter.Count.Store(0)
	for _, size := range []int{1, 10, 100} {
		values, err := repo.GetByCodes(ctx, append(append([]string{}, codes[:size]...), codes[0], "missing"))
		if err != nil || len(values) != size {
			t.Fatalf("set size %d: %d %v", size, len(values), err)
		}
		queries(t, pool, counter, 1)
	}
	if values, err := repo.GetByCodes(ctx, nil); err != nil || values == nil || len(values) != 0 {
		t.Fatal("empty set", values, err)
	}
	queries(t, pool, counter, 0)
	all, err := repo.GetAll(ctx)
	if err != nil || len(all) != 123 || all[0].BubbleCode != "B001" || all[122].BubbleCode != "B123" || len(all[0].GroupPriorities) != 1 {
		t.Fatal("complete ordered snapshot", err)
	}
	queries(t, pool, counter, 1)
	if _, err := repo.Save(ctx, configuration("b001")); err != nil {
		t.Fatal(err)
	}
	queries(t, pool, counter, 1)
	values, err := repo.GetByCodes(ctx, []string{"B001", "b001"})
	if err != nil || len(values) != 2 {
		t.Fatal("code case was normalized", values, err)
	}
	queries(t, pool, counter, 1)
}

func TestBubbleSettingsRepositoryTransactionsAndIndependentLifecycles(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	abort := errors.New("abort")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := postgres.Repository{DB: tx}
			if _, err := owned.Save(ctx, configuration("GOLD")); err != nil {
				return err
			}
			if got, err := owned.GetByCodes(ctx, []string{"GOLD"}); err != nil || len(got) != 1 {
				t.Fatal("transaction read", got, err)
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatal("caller transaction", err)
		}
		value, err := repo.GetByCode(ctx, "GOLD")
		if err != nil || rollback && value != nil || !rollback && value == nil {
			t.Fatal("save transaction ownership", value, err)
		}
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		value, err := (postgres.Repository{DB: tx}).Delete(ctx, "GOLD")
		if err != nil || value == nil {
			t.Fatal("transaction delete", value, err)
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES('Gold','GOLD');
		INSERT INTO bubbles(title,code) VALUES('Gold bubble','GOLD');
		INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Ounce','XAU','usd' FROM assets;
		INSERT INTO source_groups(title,code) VALUES('World','world');
		DELETE FROM assets; DELETE FROM bubbles; DELETE FROM source_groups`); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByCode(ctx, "GOLD"); err != nil || got == nil || len(got.SymbolCodes) != 2 || len(got.GroupPriorities) != 2 {
		t.Fatal("catalog deletion changed independent settings", got, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("repository retained connection")
	}
}

func TestBubbleSettingsRepositoryPreservesNativeFailuresAndReleasesRows(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	if _, err := repo.Save(ctx, configuration("GOLD")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE bubble_pricing_settings SET group_priorities='[{"GroupCode":1}]'`); err != nil {
		t.Fatal(err)
	}
	var decode *json.UnmarshalTypeError
	if _, err := repo.GetByCode(ctx, "GOLD"); !errors.As(err, &decode) {
		t.Fatal("scalar scan cause lost", err)
	}
	if _, err := repo.GetByCodes(ctx, []string{"GOLD"}); !errors.As(err, &decode) {
		t.Fatal("set scan cause lost", err)
	}
	if _, err := repo.GetAll(ctx); !errors.As(err, &decode) {
		t.Fatal("snapshot scan cause lost", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("scan error retained rows")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.Save(canceled, configuration("NEW")); !errors.Is(err, context.Canceled) {
		t.Fatal("save cancellation lost", err)
	}
	if _, err := repo.GetByCode(canceled, "GOLD"); !errors.Is(err, context.Canceled) {
		t.Fatal("scalar cancellation lost", err)
	}
	if _, err := repo.GetByCodes(canceled, []string{"GOLD"}); !errors.Is(err, context.Canceled) {
		t.Fatal("set cancellation lost", err)
	}
	if _, err := repo.GetAll(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal("snapshot cancellation lost", err)
	}
	if _, err := repo.Delete(canceled, "GOLD"); !errors.Is(err, context.Canceled) {
		t.Fatal("delete cancellation lost", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE bubble_pricing_settings RENAME TO unavailable_settings"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	var native *pgconn.PgError
	if _, err := repo.GetAll(ctx); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("native query failure lost", err)
	}
	queries(t, pool, counter, 1)
}
