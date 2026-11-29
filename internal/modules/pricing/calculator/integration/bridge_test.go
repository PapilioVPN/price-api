//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	pricebridge "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/bridge"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
)

func TestQueuedCalculationPublishesItsStoredPriceThroughBridge(t *testing.T) {
	f := newRuntime(t, 1)
	if err := f.stop(t.Context()); err != nil {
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
	stream := "CALCULATOR_" + uuid.NewString()[:8]
	subject := "prices." + stream
	if _, err := js.CreateStream(t.Context(), jetstream.StreamConfig{Name: stream, Subjects: []string{subject}}); err != nil {
		t.Fatal(err)
	}
	defer js.DeleteStream(context.Background(), stream)
	consumer, err := js.CreateOrUpdateConsumer(t.Context(), stream, jetstream.ConsumerConfig{AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	f.bridgeConfig = settings.BridgeConfig{Enabled: true, URL: url, Subject: subject, Stream: stream, ConnectTimeout: time.Second}
	// Existing fixtures use short shutdown policies; this test exercises the real relay.
	startModule(t, f)
	receipt := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	worker := startWorker(t, f, f.mux, time.Second)
	defer worker.Shutdown()
	await(t, f, receipt, asynq.TaskStateCompleted)
	msg, err := consumer.Next(jetstream.FetchMaxWait(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var event pricebridge.Price
	if err := json.Unmarshal(msg.Data(), &event); err != nil {
		t.Fatal(err)
	}
	stored, err := f.prices.GetPrice(t.Context(), f.codes[0])
	if err != nil || stored == nil || event.Code != stored.AssetCode || event.Price == nil || *event.Price != *stored.Amounts.Price || event.Fee == nil || *event.Fee != *stored.Amounts.Fee || !event.CalculatedAt.Equal(stored.CalculatedAt) {
		t.Fatalf("bridge/cache mismatch: %s, %v", msg.Data(), err)
	}
	if err := msg.DoubleAck(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Stop the module before the test removes the stream and connection.
	stopCtx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := f.stop(stopCtx); err != nil {
		t.Fatal(err)
	}
}
