//go:build integration

package bridge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	bridgepublisher "github.com/PapilioVPN/go-bridge/brokers/nats/publisher"
	"github.com/PapilioVPN/go-bridge/brokers/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricebridge "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/bridge"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func route(t *testing.T) *outbox.Route[pricebridge.Price] {
	t.Helper()
	r, err := outbox.New[pricebridge.Price](outbox.Config{Key: pricebridge.RouteKey, Table: pricebridge.OutboxTable})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func result(code string) domain.Result {
	price, buy, fee := int64(9007199254740993), int64(0), int64(-4000)
	return domain.Result{RunID: "bridge-test", AssetID: 1, AssetCode: code,
		Status: domain.StatusSuccess, Currency: symboldomain.CurrencyRial,
		CalculatedAt: time.Date(2026, 11, 21, 8, 30, 0, 123, time.UTC),
		Amounts:      money.Amounts{Price: &price, BuyPrice: &buy, Fee: &fee}}
}

func TestOutboxNativeBatchCostsAndFailurePreserveCachedPrice(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	publisher := &pricebridge.Publisher{Pool: pool, Route: route(t)}
	for _, size := range []int{1, 10, 100} {
		values := make([]domain.Result, size)
		for i := range values {
			values[i] = result(fmt.Sprintf("asset-%d", i))
		}
		counter.Count.Store(0)
		if err := publisher.PublishPrices(ctx, values); err != nil {
			t.Fatal(err)
		}
		if got := counter.Count.Load(); got != 3 {
			t.Fatalf("batch %d: %d SQL calls, want BEGIN/INSERT/COMMIT", size, got)
		}
	}
	counter.Count.Store(0)
	if err := publisher.PublishPrices(ctx, nil); err != nil || counter.Count.Load() != 0 {
		t.Fatal("empty batch performed I/O", err)
	}
	if err := (&pricebridge.Publisher{}).PublishPrice(ctx, result("disabled")); err != nil {
		t.Fatal(err)
	}

	_, client, _ := testutil.Redis(t)
	store := pricestore.Repository{Client: client}
	value := result("bridge-" + uuid.NewString())
	t.Cleanup(func() {
		_ = client.HDel(context.Background(), "assets:price", value.AssetCode).Err()
		_ = client.HDel(context.Background(), "pricing:calculator:runs", value.AssetCode).Err()
	})
	if err := store.Save(ctx, value); err != nil {
		t.Fatal(err)
	}
	// Force a real SQL insertion failure after Redis has committed.
	if _, err := pool.Exec(ctx, `ALTER TABLE asset_prices_outbox RENAME TO offline_outbox`); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if err := publisher.PublishPrice(ctx, value); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("SQL cause lost", err)
	}
	got, err := store.GetPrice(ctx, value.AssetCode)
	if err != nil || got == nil || !reflect.DeepEqual(got.Amounts, value.Amounts) {
		t.Fatal("committed price changed on outbox failure", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed publication retained a transaction")
	}
}

func TestRelayDeliversPendingPricesAndDeletesOnlyAcknowledgedMessages(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	// The native SQL subscriber holds a connection until broker ACK. Allow a
	// second test connection so we can inspect pending rows during that wait.
	config := pool.Config()
	config.MaxConns = 2
	relayPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer relayPool.Close()
	publisher := &pricebridge.Publisher{Pool: relayPool, Route: route(t)}
	first, second := result("gold18"), result("mazane18")
	if err := publisher.PublishPrice(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := publisher.PublishPrices(ctx, []domain.Result{second}); err != nil {
		t.Fatal(err)
	}

	url := os.Getenv("TEST_PRICE_NATS_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_NATS_URL is required")
	}
	conn, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	js, err := jetstream.New(conn)
	if err != nil {
		t.Fatal(err)
	}
	stream := "PRICES_" + uuid.NewString()[:8]
	subject := "prices." + stream
	// Start with no stream: JetStream must reject publication and retain the rows.
	relay := &pricebridge.Relay{Prices: publisher, Config: bridgepublisher.Config{Connection: conn, Subject: subject, Stream: stream}, CloseTimeout: time.Second}
	if err := relay.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := relay.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	}()
	// Explicitly reject the first publish. A silent subscriber would mask NATS's
	// no-responders response and leave publication waiting for its full timeout.
	probe, err := conn.SubscribeSync(subject)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Unsubscribe()
	if err := conn.Flush(); err != nil {
		t.Fatal(err)
	}
	rejected, err := probe.NextMsg(3 * time.Second)
	if err != nil {
		t.Fatal("relay did not attempt delivery", err)
	}
	if err := rejected.Respond([]byte(`{"error":{"code":503,"description":"test stream unavailable"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := probe.Unsubscribe(); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM asset_prices_outbox`).Scan(&pending); err != nil || pending != 2 {
		t.Fatal("unconfirmed messages removed", pending, err)
	}
	if _, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: stream, Subjects: []string{subject}}); err != nil {
		t.Fatal(err)
	}
	defer js.DeleteStream(context.Background(), stream)
	consumer, err := js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for len(seen) < 2 {
		msg, err := consumer.Next(jetstream.FetchMaxWait(5 * time.Second))
		if err != nil {
			t.Fatal(err)
		}
		var got pricebridge.Price
		if err := json.Unmarshal(msg.Data(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Price == nil || *got.Price != *first.Amounts.Price || got.BuyPrice == nil || *got.BuyPrice != 0 || got.SellPrice != nil || got.Fee == nil || *got.Fee != -4000 || !got.CalculatedAt.Equal(first.CalculatedAt) || got.Currency != first.Currency {
			t.Fatalf("wire lost precision/presence: %s", msg.Data())
		}
		if got.Code != first.AssetCode && got.Code != second.AssetCode {
			t.Fatalf("unexpected asset: %s", msg.Data())
		}
		if msg.Headers().Get("event_id") == "" || msg.Headers().Get("event_id") != msg.Headers().Get("Nats-Msg-Id") {
			t.Fatal("delivery identity missing")
		}
		seen[got.Code] = true
		if err := msg.DoubleAck(ctx); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM asset_prices_outbox`).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("acknowledged outbox messages retained", pending)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
