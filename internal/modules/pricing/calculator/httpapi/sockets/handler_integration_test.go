//go:build integration

package sockets_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/sockets"
	priceredis "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const key = "socket-test-core-key"

func token(t *testing.T, mask uint64, expiry time.Time) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "socket-session",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": expiry.Unix(),
		"data": map[string]map[string]uint64{"scopes": {"pricing": mask}},
	}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestPublicPrivateVisibilityCredentialsAndShutdown(t *testing.T) {
	ctx, client, _ := testutil.Redis(t)
	channel := "socket-test:" + uuid.NewString()
	handler, err := sockets.New(client, settings.WebSocketConfig{Enabled: true, Channel: channel, MaxConnections: 2, MaxMessageBytes: 1024, WriteTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	handler.RegisterRoutes(router, []byte(key), "pricing")
	server := httptest.NewServer(router)
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := handler.Close(shutdown); err != nil {
			t.Error(err)
		}
		server.Close()
	})
	base := "ws" + strings.TrimPrefix(server.URL, "http")
	for _, auth := range []string{"", token(t, 2, time.Now().Add(time.Minute))} {
		headers := http.Header{}
		if auth != "" {
			headers.Set("Authorization", "Bearer "+auth)
		}
		_, response, err := websocket.Dial(ctx, base+"/admin/assets/prices/ws", &websocket.DialOptions{HTTPHeader: headers})
		want := 401
		if auth != "" {
			want = 403
		}
		if err == nil || response == nil || response.StatusCode != want {
			t.Fatal("private upgrade admitted invalid credentials", err)
		}
		response.Body.Close()
	}
	_, response, err := websocket.Dial(ctx, base+"/assets/prices/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://untrusted.example"}}})
	if err == nil || response == nil || response.StatusCode != 403 {
		t.Fatal("untrusted origin admitted", err)
	}
	response.Body.Close()
	public, _, err := websocket.Dial(ctx, base+"/assets/prices/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer public.CloseNow()
	private, _, err := websocket.Dial(ctx, base+"/admin/assets/prices/ws", &websocket.DialOptions{Subprotocols: []string{"prices.v1", "bearer." + token(t, 1, time.Now().Add(time.Minute))}})
	if err != nil {
		t.Fatal(err)
	}
	defer private.CloseNow()
	if private.Subprotocol() != "prices.v1" {
		t.Fatal("JWT echoed in negotiated protocol")
	}
	_, response, err = websocket.Dial(ctx, base+"/assets/prices/ws", nil)
	if err == nil || response == nil || response.StatusCode != 503 {
		t.Fatal("connection bound ignored", err)
	}
	response.Body.Close()
	deadline := time.Now().Add(time.Second)
	for {
		counts, err := client.PubSubNumSub(ctx, channel+":public", channel+":private").Result()
		if err != nil {
			t.Fatal(err)
		}
		if counts[channel+":public"] == 1 && counts[channel+":private"] == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("socket subscriptions not ready")
		}
		time.Sleep(time.Millisecond)
	}
	amount, buy, sell, fee := int64(9007199254740993), int64(0), int64(100), int64(-4)
	value := domain.Result{AssetCode: "visible", Status: domain.StatusSuccess, Amounts: money.Amounts{Price: &amount, BuyPrice: &buy, SellPrice: &sell, Fee: &fee}}
	hidden := value
	hidden.AssetCode = "hidden"
	updates := priceredis.Updates{Client: client, Channel: channel, EncodePrivate: sockets.EncodePrivate}
	if err := updates.PublishUpdates(ctx, []domain.PriceUpdate{{Result: hidden}, {Result: value, Public: true}}); err != nil {
		t.Fatal(err)
	}
	var publicValue map[string]json.RawMessage
	if err := wsjson.Read(ctx, public, &publicValue); err != nil {
		t.Fatal(err)
	}
	if len(publicValue) != 2 || string(publicValue["code"]) != `"visible"` || string(publicValue["price"]) != "9007199254740993" {
		t.Fatal("public fields or visibility leaked", publicValue)
	}
	for _, code := range []string{"hidden", "visible"} {
		var privateValue map[string]json.RawMessage
		if err := wsjson.Read(ctx, private, &privateValue); err != nil {
			t.Fatal(err)
		}
		if string(privateValue["asset_code"]) != `"`+code+`"` || string(privateValue["buy_price"]) != "0" || string(privateValue["sell_price"]) != "100" || string(privateValue["fee"]) != "-4" || string(privateValue["price"]) != "9007199254740993" {
			t.Fatal("private price fields lost", privateValue)
		}
	}
	publicClosed, privateClosed := public.CloseRead(ctx), private.CloseRead(ctx)
	shutdown, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := handler.Close(shutdown); err != nil {
		t.Fatal(err)
	}
	for _, closed := range []context.Context{publicClosed, privateClosed} {
		select {
		case <-closed.Done():
		case <-shutdown.Done():
			t.Fatal("socket survived shutdown")
		}
	}
}

func TestPrivateSocketClosesWhenJWTExpires(t *testing.T) {
	ctx, client, _ := testutil.Redis(t)
	channel := "socket-test:" + uuid.NewString()
	handler, err := sockets.New(client, settings.WebSocketConfig{Enabled: true, Channel: channel, MaxConnections: 1, MaxMessageBytes: 1024, WriteTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	handler.RegisterRoutes(router, []byte(key), "pricing")
	server := httptest.NewServer(router)
	defer server.Close()
	defer handler.Close(ctx)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/admin/assets/prices/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token(t, 1, time.Now().Add(2*time.Second))}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, _, err := conn.Read(readCtx); err == nil || readCtx.Err() != nil {
		t.Fatal("expired JWT kept socket open", err)
	}
}
