//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
)

func TestConfigurationCancellationAndNativeFailures(t *testing.T) {
	f := configurationFixture(t)
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	for _, read := range []func() error{
		func() error { _, err := f.repository.GetByFetcherID(canceled, f.fetcherID); return err },
		func() error { _, err := f.repository.GetActive(canceled); return err },
		func() error { _, err := f.repository.GetByFetcherIDs(canceled, []int64{f.fetcherID}); return err },
		func() error { _, err := f.repository.GetByProviderID(canceled, f.providerID); return err },
	} {
		if err := read(); !errors.Is(err, context.Canceled) || f.pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("cancellation or resource cleanup lost: %v", err)
		}
	}
	reads := []func() error{
		func() error { _, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID); return err },
		func() error { _, err := f.repository.GetActive(f.ctx); return err },
		func() error { _, err := f.repository.GetByFetcherIDs(f.ctx, []int64{f.fetcherID}); return err },
		func() error { _, err := f.repository.GetByProviderID(f.ctx, f.providerID); return err },
	}
	for _, tableAndColumn := range [][2]string{{"fetchers", "request"}, {"extractors", "fields"}} {
		table, column := tableAndColumn[0], tableAndColumn[1]
		if _, err := f.pool.Exec(f.ctx, "ALTER TABLE "+table+" RENAME COLUMN "+column+" TO unavailable"); err != nil {
			t.Fatal(err)
		}
		for _, read := range reads {
			var native *pgconn.PgError
			if err := read(); !errors.As(err, &native) || native.Code != "42703" || f.pool.Stat().AcquiredConns() != 0 {
				t.Fatalf("%s SQL cause/cleanup lost: %v", table, err)
			}
		}
		if _, err := f.pool.Exec(f.ctx, "ALTER TABLE "+table+" RENAME COLUMN unavailable TO "+column); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET "+column+"='\"invalid object\"'::jsonb"); err != nil {
			t.Fatal(err)
		}
		for _, read := range reads {
			var decoding *json.UnmarshalTypeError
			if err := read(); !errors.As(err, &decoding) || f.pool.Stat().AcquiredConns() != 0 {
				t.Fatalf("%s JSON cause/cleanup lost: %v", table, err)
			}
		}
		if table == "fetchers" {
			if _, err := f.pool.Exec(f.ctx, "UPDATE fetchers SET request=$1", f.request); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestConfigurationReadBorrowsCallerTransaction(t *testing.T) {
	f := configurationFixture(t)
	for _, commit := range []bool{false, true} {
		tx, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		if _, err := tx.Exec(f.ctx, `UPDATE providers SET credentials='{"token":"uncommitted"}' WHERE id=$1`, f.providerID); err != nil {
			t.Fatal(err)
		}
		repository := enginestore.Repository{DB: tx}
		got, err := repository.GetByFetcherID(f.ctx, f.fetcherID)
		if err != nil || got == nil || got.Credentials["token"] != "uncommitted" {
			t.Fatalf("transaction's own data not read: %v", err)
		}
		if _, err := repository.GetActive(f.ctx); err != nil {
			t.Fatalf("reader completed or damaged caller transaction: %v", err)
		}
		if commit {
			err = tx.Commit(f.ctx)
		} else {
			err = tx.Rollback(f.ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		current, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
		want := "test-token"
		if commit {
			want = "uncommitted"
		}
		if err != nil || current == nil || current.Credentials["token"] != want || f.pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("caller transaction outcome not preserved: commit=%v error=%v", commit, err)
		}
	}
}
