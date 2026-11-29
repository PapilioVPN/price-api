//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	bubbleservice "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	bubblepg "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestBubbleCollectionServiceUsesNativeSetPaths(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	service := bubbleservice.Collection{Repository: bubblepg.Repository{DB: pool}}
	rows, err := pool.Query(ctx, `INSERT INTO bubbles (title, code, is_active, priority)
		SELECT 'Bubble ' || n, 'CODE_' || n, n % 2 = 0, n
		FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			counter.Count.Store(0)
			byID, err := service.GetByIDs(ctx, append(append([]int64{}, ids[:size]...), ids[0], 999999))
			if err != nil || len(byID) != size || counter.Count.Load() != 1 {
				t.Fatalf("ID set: count=%d queries=%d error=%v", len(byID), counter.Count.Load(), err)
			}
			codes := make([]string, size)
			for i := range codes {
				codes[i] = fmt.Sprintf("CODE_%d", i+1)
			}
			counter.Count.Store(0)
			byCode, err := service.GetByCodes(ctx, append(codes, codes[0], "missing"))
			if err != nil || len(byCode) != size || counter.Count.Load() != 1 {
				t.Fatalf("code set: count=%d queries=%d error=%v", len(byCode), counter.Count.Load(), err)
			}
			counter.Count.Store(0)
			page, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: size})
			if err != nil || len(page.Items) != size || page.Total != 100 || counter.Count.Load() != 2 {
				t.Fatalf("page: count=%d total=%d queries=%d error=%v", len(page.Items), page.Total, counter.Count.Load(), err)
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("collection retained a pooled connection")
			}
		})
	}
	query, active := "CODE_", false
	page, err := service.List(ctx, domain.ListInput{Page: 101, PerPage: 1, Query: &query, IsActive: &active})
	if err != nil || page.Total != 50 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost its filtered total: %+v, %v", page, err)
	}
	counter.Count.Store(0)
	if result, err := service.GetByIDs(ctx, nil); err != nil || result == nil || len(result) != 0 {
		t.Fatalf("empty IDs: %+v, %v", result, err)
	}
	if result, err := service.GetByCodes(ctx, []string{}); err != nil || result == nil || len(result) != 0 {
		t.Fatalf("empty codes: %+v, %v", result, err)
	}
	for name, operation := range map[string]func() error{
		"IDs":      func() error { _, err := service.GetByIDs(ctx, []int64{0}); return err },
		"codes":    func() error { _, err := service.GetByCodes(ctx, []string{" "}); return err },
		"per_page": func() error { _, err := service.List(ctx, domain.ListInput{Page: 1}); return err },
		"page":     func() error { _, err := service.List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err },
	} {
		if err := operation(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid %s: %v", name, err)
		}
	}
	if counter.Count.Load() != 0 {
		t.Fatal("empty or invalid collection input performed I/O")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.GetByIDs(canceled, ids[:1]); !errors.Is(err, context.Canceled) {
		t.Fatalf("ID set lost cancellation: %v", err)
	}
	if _, err := service.GetByCodes(canceled, []string{"CODE_1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("code set lost cancellation: %v", err)
	}
	if _, err := service.List(canceled, domain.ListInput{Page: 1, PerPage: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("page lost cancellation: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("canceled collection retained a connection")
	}
}
