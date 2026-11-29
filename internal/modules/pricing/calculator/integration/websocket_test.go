//go:build integration

package integration_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/public"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
)

func TestQueuedCalculationEmitsPublicSocketPriceWithoutBridgeEnabled(t *testing.T) {
	f := newRuntime(t, 1)
	if err := f.stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), "UPDATE asset_pricing_settings SET interval_ns=$1", int64(time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.webSocketConfig = settings.WebSocketConfig{Enabled: true, Channel: f.prefix + ":updates", MaxConnections: 2, MaxMessageBytes: 1024, WriteTimeout: time.Second}
	startModule(t, f)
	server := httptest.NewServer(f.router)
	defer server.Close()
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"/assets/prices/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	deadline := time.Now().Add(time.Second)
	for {
		counts, err := f.prices.Client.PubSubNumSub(t.Context(), f.webSocketConfig.Channel+":public").Result()
		if err != nil {
			t.Fatal(err)
		}
		if counts[f.webSocketConfig.Channel+":public"] > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("live subscription did not start")
		}
		time.Sleep(time.Millisecond)
	}
	receipt := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	worker := startWorker(t, f, f.mux, time.Second)
	defer worker.Shutdown()
	await(t, f, receipt, asynq.TaskStateCompleted)
	var update public.Price
	if err := wsjson.Read(f.ctx, conn, &update); err != nil {
		t.Fatal(err)
	}
	saved, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || saved == nil || update.Code != saved.AssetCode || update.Price != *saved.Amounts.Price {
		t.Fatal("socket did not emit the committed price", update, err)
	}
}
