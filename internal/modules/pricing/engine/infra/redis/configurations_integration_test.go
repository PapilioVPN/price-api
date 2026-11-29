//go:build integration

package redis

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

func TestConfigurationForgetPreservesAllLatestPriceAndRunData(t *testing.T) {
	ctx, quotes, counter, inputs := setup(t, 1)
	if err := quotes.Save(ctx, inputs[0]); err != nil {
		t.Fatal(err)
	}
	store := ConfigurationCache{Client: quotes.Client, Key: "test:configuration:" + inputs[0].Run.FetcherCode, TTL: time.Minute}
	t.Cleanup(func() { _ = store.Client.Del(context.Background(), store.Key).Err() })
	revision := time.Now().UTC()
	value := domain.FetcherConfiguration{ID: 1, Credentials: map[string]string{"token": "retained"}, LoginUpdatedAt: &revision,
		AutoLogin: &logindomain.AutoLogin{Enabled: true, Triggers: []logindomain.ResponseCondition{{Checks: []logindomain.Check{{
			Selector: logindomain.Selector{Source: logindomain.ValueJSONPath, Path: "$.expired"}, Operator: logindomain.CompareEqual, Value: json.RawMessage(`false`),
		}}}}}}
	if err := store.Store(ctx, value); err != nil {
		t.Fatal(err)
	}
	hit, err := store.FindByFetcherID(ctx, 1)
	if err != nil || hit.Credentials["token"] != "retained" || !hit.LoginUpdatedAt.Equal(revision) || string(hit.AutoLogin.Triggers[0].Checks[0].Value) != "false" {
		t.Fatal("credential/recovery policy round trip", err)
	}
	counter.Reset()
	if err := store.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	assertPipeline(t, counter, 1)
	if store.Client.Exists(ctx, store.Key).Val() != 0 {
		t.Fatal("configuration not forgotten")
	}
	values, err := quotes.GetQuotesBySymbolCode(ctx, inputs[0].Run.FetcherCode)
	if err != nil || len(values) != 1 || values[0].RunID != inputs[0].Run.RunID {
		t.Fatal("forget removed source quote", err)
	}
	state, err := quotes.GetFetcherState(ctx, inputs[0].Run.FetcherCode)
	if err != nil || state == nil || state.Statistics.Runs != 1 {
		t.Fatal("forget removed run/counters", err)
	}
	if ttl := store.Client.TTL(ctx, quotesKey(inputs[0].Run.FetcherCode)).Val(); ttl != -1 {
		t.Fatal("configuration TTL affected source price", ttl)
	}
}

func TestConfigurationCorruptFieldAndEmptyBatch(t *testing.T) {
	ctx, quotes, counter, _ := setup(t, 0)
	store := ConfigurationCache{Client: quotes.Client, Key: "test:configuration:" + t.Name(), TTL: time.Minute}
	t.Cleanup(func() { _ = store.Client.Del(context.Background(), store.Key).Err() })
	if _, err := store.GetByFetcherIDs(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMany(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("empty batch performed I/O")
	}
	if err := store.Client.HSet(ctx, store.Key, "fetcher:1", "{invalid").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FindByFetcherID(ctx, 1); err == nil {
		t.Fatal("scalar corruption hidden")
	}
	if _, err := store.GetByFetcherIDs(ctx, []int64{1}); err == nil {
		t.Fatal("set corruption hidden")
	}
}
