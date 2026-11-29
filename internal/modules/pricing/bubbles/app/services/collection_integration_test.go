//go:build integration

package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
)

func TestBubblePricingServicesCollectionsUseIndependentNativeSetReads(t *testing.T) {
	ctx, pool, counter, _ := setup(t, 1)
	rows, err := pool.Query(ctx, `INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		SELECT 'B'||lpad(n::text,3,'0'),ARRAY['X001'],'median','[{"GroupCode":"G001","Priority":0}]'::jsonb
		FROM generate_series(1,123) n RETURNING bubble_code`)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	collection := services.Collection{Repository: postgres.Repository{DB: pool}}
	counter.Count.Store(0)
	for _, size := range []int{1, 10, 100} {
		values, err := collection.GetByCodes(ctx, append(append([]string{}, codes[:size]...), codes[0], "missing"))
		if err != nil || len(values) != size {
			t.Fatalf("set %d: %d %v", size, len(values), err)
		}
		queries(t, pool, counter, 1)
	}
	if values, err := collection.GetByCodes(ctx, nil); err != nil || values == nil || len(values) != 0 {
		t.Fatal("empty collection", values, err)
	}
	queries(t, pool, counter, 0)
	if values, err := collection.GetAll(ctx); err != nil || len(values) != 123 || values[0].BubbleCode != "B001" || values[122].BubbleCode != "B123" {
		t.Fatal("complete saved snapshot", err)
	}
	queries(t, pool, counter, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := collection.GetByCodes(canceled, []string{"B001"}); !errors.Is(err, context.Canceled) {
		t.Fatal("set cancellation lost", err)
	}
	if _, err := collection.GetAll(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal("snapshot cancellation lost", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE bubble_pricing_settings RENAME TO unavailable"); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if _, err := collection.GetByCodes(ctx, []string{"B001"}); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("set storage failure lost", err)
	}
	if _, err := collection.GetAll(ctx); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("snapshot storage failure lost", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("collection retained connection")
	}
}
