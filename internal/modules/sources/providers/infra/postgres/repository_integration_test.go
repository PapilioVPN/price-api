//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	providerstore "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestProviderUsageReadsOneExistsQuery(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	var groupID, unusedID int64
	for code, id := range map[string]*int64{"USED": &groupID, "UNUSED": &unusedID} {
		if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ($1, $2) RETURNING id", code, code).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	repo := providerstore.Repository{DB: pool}
	assertUsage := func(id int64, want bool) {
		t.Helper()
		counter.Count.Store(0)
		found, err := repo.ExistsByGroupID(ctx, id)
		if err != nil || found != want || counter.Count.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("usage=%v want=%v queries=%d error=%v", found, want, counter.Count.Load(), err)
		}
	}
	assertUsage(groupID, false)
	previous := 0
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			if _, err := pool.Exec(ctx, `INSERT INTO providers (group_id, title, code, is_active)
				SELECT $1, 'Provider ' || n, 'PROVIDER_' || n, false FROM generate_series($2::int, $3::int) AS n`,
				groupID, previous+1, size); err != nil {
				t.Fatal(err)
			}
			assertUsage(groupID, true)
			assertUsage(unusedID, false)
		})
		previous = size
	}
	assertUsage(-1, false)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "INSERT INTO providers (group_id, title, code) VALUES ($1, $2, $3)", unusedID, "Pending", "PENDING"); err != nil {
		t.Fatal(err)
	}
	if found, err := (providerstore.Repository{DB: tx}).ExistsByGroupID(ctx, unusedID); err != nil || !found {
		t.Fatalf("usage did not join the caller's transaction: found=%v error=%v", found, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	assertUsage(unusedID, false)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.ExistsByGroupID(canceled, groupID); !errors.Is(err, context.Canceled) {
		t.Fatalf("usage lost cancellation: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE providers RENAME COLUMN group_id TO unavailable_group_id"); err != nil {
		t.Fatal(err)
	}
	_, err = repo.ExistsByGroupID(ctx, groupID)
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "42703" || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("usage lost its native error or retained a connection: %v", err)
	}
}
