//go:build integration

package postgres_test

import (
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestAssetVisibilityUpgradeKeepsExistingAssetsVisible(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES ('Existing','EXISTING')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	var hidden, active bool
	if err := pool.QueryRow(ctx, "SELECT is_hidden,is_active FROM assets WHERE code='EXISTING'").Scan(&hidden, &active); err != nil || hidden || !active {
		t.Fatal("upgrade changed existing visibility", hidden, active, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE assets SET is_hidden=TRUE WHERE code='EXISTING'"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := pool.QueryRow(ctx, "SELECT title FROM assets WHERE code='EXISTING'").Scan(&title); err != nil || title != "Existing" {
		t.Fatal("down removed asset data", title, err)
	}
	if _, err := provider.UpTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT is_hidden FROM assets WHERE code='EXISTING'").Scan(&hidden); err != nil || hidden {
		t.Fatal(hidden, err)
	}
}
