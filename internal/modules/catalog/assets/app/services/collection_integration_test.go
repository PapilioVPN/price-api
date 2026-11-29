//go:build integration

package services_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	assetservice "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	assetpg "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestCollectionServiceUsesNativeSetPaths(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := assetpg.Repository{DB: pool}
	service := assetservice.Collection{Repository: repo}
	rows, err := pool.Query(ctx, `INSERT INTO assets (title, code, is_active, priority)
		SELECT 'Asset ' || n, 'CODE_' || n, n % 2 = 0, n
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
			byID, err := service.GetByIDs(ctx, ids[:size])
			if err != nil || len(byID) != size || counter.Count.Load() != 1 {
				t.Fatalf("ID set: count=%d queries=%d error=%v", len(byID), counter.Count.Load(), err)
			}
			codes := make([]string, size)
			for i := range codes {
				codes[i] = fmt.Sprintf("CODE_%d", i+1)
			}
			counter.Count.Store(0)
			byCode, err := service.GetByCodes(ctx, codes)
			if err != nil || len(byCode) != size || counter.Count.Load() != 1 {
				t.Fatalf("code set: count=%d queries=%d error=%v", len(byCode), counter.Count.Load(), err)
			}
			counter.Count.Store(0)
			page, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: size})
			if err != nil || len(page.Items) != size || page.Total != 100 || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d error=%v", page, counter.Count.Load(), err)
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("collection service retained a pooled connection")
			}
		})
	}
	counter.Count.Store(0)
	if rows, err := service.GetByIDs(ctx, nil); err != nil || len(rows) != 0 {
		t.Fatalf("empty ID set: %+v, %v", rows, err)
	}
	if rows, err := service.GetByCodes(ctx, nil); err != nil || len(rows) != 0 {
		t.Fatalf("empty code set: %+v, %v", rows, err)
	}
	if counter.Count.Load() != 0 {
		t.Fatal("empty sets performed I/O")
	}
	if _, err := service.GetByIDs(ctx, []int64{0}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid ID set: %v", err)
	}
	if _, err := service.GetByCodes(ctx, []string{" "}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid code set: %v", err)
	}
	if _, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: 0}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid per_page: %v", err)
	}
	if _, err := service.List(ctx, domain.ListInput{Page: 0, PerPage: 1}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid page number: %v", err)
	}
	if counter.Count.Load() != 0 {
		t.Fatal("invalid collection input performed I/O")
	}
}
