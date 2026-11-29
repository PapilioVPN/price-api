//go:build integration

package redis

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

func TestCalculatorConfigurationForgetPreservesFinalPriceAndLatestRun(t *testing.T) {
	ctx, repo, counter, values := setup(t, 1)
	if err := repo.Save(ctx, values[0]); err != nil {
		t.Fatal(err)
	}
	store := ConfigurationCache{Client: repo.Client, Key: "test:configuration:" + values[0].AssetCode, TTL: time.Minute}
	t.Cleanup(func() { _ = store.Client.Del(context.Background(), store.Key).Err() })
	if err := store.StoreSelection(ctx, "active", []domain.Configuration{{AssetID: 1, AssetCode: values[0].AssetCode, ScheduleEnabled: true}}); err != nil {
		t.Fatal(err)
	}
	counter.Reset()
	if err := store.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	assertWrite(t, counter)
	price, err := repo.GetPrice(ctx, values[0].AssetCode)
	if err != nil || !reflect.DeepEqual(price, &values[0]) {
		t.Fatal("forget removed or changed final price", err)
	}
	run, err := repo.GetLatestRun(ctx, values[0].AssetCode)
	if err != nil || !reflect.DeepEqual(run, &values[0]) {
		t.Fatal("forget removed or changed latest run", err)
	}
	if repo.Client.TTL(ctx, pricesKey).Val() != -1 || repo.Client.TTL(ctx, runsKey).Val() != -1 {
		t.Fatal("configuration expiry affected current prices/runs")
	}
}
