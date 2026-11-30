//go:build integration

package services_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/PapilioVPN/go-bridge/brokers/outbox"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	calculatorservices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/sockets"
	pricebridge "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/bridge"
	priceredis "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestLiveNotificationBatchUsesOneCatalogReadAndOneRedisTransaction(t *testing.T) {
	ctx, pool, queries := testutil.Postgres(t)
	_, client, dispatch := testutil.Redis(t)
	if _, err := pool.Exec(ctx, `INSERT INTO assets (title,code,is_hidden,is_active)
		SELECT 'Asset','notify-'||n,n%2=0,n%3<>0 FROM generate_series(1,100) n`); err != nil {
		t.Fatal(err)
	}
	n := calculatorservices.Notifications{Bridge: &pricebridge.Publisher{}, Updates: priceredis.Updates{Client: client, Channel: "notification-test", EncodePrivate: sockets.EncodePrivate}, Catalog: services.Catalog{Repository: assetstore.Repository{DB: pool}}}
	for _, size := range []int{1, 10, 100} {
		values := make([]domain.Result, size)
		for i := range values {
			values[i] = domain.Result{AssetCode: fmt.Sprintf("notify-%d", i+1)}
		}
		queries.Count.Store(0)
		dispatch.Reset()
		if err := n.PublishPrices(ctx, values); err != nil {
			t.Fatal(err)
		}
		if queries.Count.Load() != 1 || dispatch.Transactions.Load() != 1 || dispatch.Pipelines.Load() != 1 {
			t.Fatalf("batch %d introduced per-asset storage calls", size)
		}
	}
	queries.Count.Store(0)
	dispatch.Reset()
	if err := n.PublishPrices(ctx, nil); err != nil || queries.Count.Load() != 0 || dispatch.Pipelines.Load() != 0 {
		t.Fatal("empty set performed I/O", err)
	}
	// A broken live/catalog path must not suppress durable Bridge delivery.
	route, err := outbox.New[pricebridge.Price](outbox.Config{Key: pricebridge.RouteKey, Table: pricebridge.OutboxTable})
	if err != nil {
		t.Fatal(err)
	}
	n.Bridge = &pricebridge.Publisher{Pool: pool, Route: route}
	if _, err := pool.Exec(ctx, `ALTER TABLE assets RENAME TO unavailable_assets`); err != nil {
		t.Fatal(err)
	}
	if err := n.PublishPrice(context.Background(), domain.Result{AssetCode: "notify-1"}); err == nil {
		t.Fatal("live failure was hidden")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_prices_outbox").Scan(&count); err != nil || count != 1 {
		t.Fatal("live failure suppressed Bridge", count, err)
	}
}
