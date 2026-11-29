//go:build integration

package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func setup(t *testing.T, n int) (context.Context, Repository, *testutil.RedisCounter, []domain.Result) {
	t.Helper()
	ctx, client, c := testutil.Redis(t)
	prefix := uuid.NewString()
	values := make([]domain.Result, n)
	codes := make([]string, n)
	for i := range values {
		value, zero, fee := int64(math.MaxInt64), int64(0), int64(-1)
		code := fmt.Sprintf("%s-%d", prefix, i)
		codes[i] = code
		values[i] = domain.Result{RunID: "first", AssetID: int64(i + 1), AssetCode: code, Status: domain.StatusSuccess, Currency: "rial",
			CalculatedAt: time.Unix(10, 0).UTC(), ObservedAt: time.Unix(1, 0).UTC(), Amounts: money.Amounts{Price: &value, BuyPrice: &zero, Fee: &fee},
			Decisions: []domain.QuoteDecision{{Quote: enginedomain.Quote{SymbolCode: code, Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Raw: json.RawMessage(`9223372036854775807.9`)}}}, Reason: domain.ReasonSelected}}}
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := client.HDel(cleanup, pricesKey, codes...).Err(); err != nil {
			t.Error(err)
		}
		if err := client.HDel(cleanup, runsKey, codes...).Err(); err != nil {
			t.Error(err)
		}
	})
	return ctx, Repository{Client: client}, c, values
}
func assertWrite(t *testing.T, c *testutil.RedisCounter) {
	t.Helper()
	if c.Single.Load() != 0 || c.Pipelines.Load() != 1 || c.Transactions.Load() != 1 {
		t.Fatalf("singles=%d pipelines=%d transactions=%d", c.Single.Load(), c.Pipelines.Load(), c.Transactions.Load())
	}
}

func TestCalculatorRedisKeepsLastSuccessfulPriceAndLatestAttempt(t *testing.T) {
	ctx, repo, c, values := setup(t, 1)
	first := values[0]
	if err := repo.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	assertWrite(t, c)
	got, err := repo.GetPrice(ctx, first.AssetCode)
	if err != nil || !reflect.DeepEqual(got, &first) {
		t.Fatalf("complete int64 price or trace lost: %v", err)
	}
	failed := first
	failed.RunID, failed.Status, failed.Amounts = "failed", domain.StatusUnavailable, money.Amounts{}
	failed.Error = &domain.Failure{Kind: "no_valid_quote", Message: "sources unavailable"}
	c.Reset()
	if err := repo.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	assertWrite(t, c)
	price, err := repo.GetPrice(ctx, first.AssetCode)
	if err != nil || !reflect.DeepEqual(price, &first) {
		t.Fatal("failure replaced last successful price", err)
	}
	latest, err := repo.GetLatestRun(ctx, first.AssetCode)
	if err != nil || !reflect.DeepEqual(latest, &failed) {
		t.Fatal("latest failure was not retained separately", err)
	}
	// Native submission order wins, even for an older observation. Replacements
	// are complete: removed sell/fee fields do not merge with the previous value.
	replacement := first
	n := int64(5)
	replacement.RunID, replacement.ObservedAt, replacement.Amounts = "replacement", time.Unix(0, 0).UTC(), money.Amounts{Price: &n}
	if err := repo.Save(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	price, err = repo.GetPrice(ctx, first.AssetCode)
	if err != nil || !reflect.DeepEqual(price, &replacement) {
		t.Fatal("latest-value replacement merged old fields or arbitrated time", err)
	}
	for _, key := range []string{pricesKey, runsKey} {
		ttl, err := repo.Client.TTL(ctx, key).Result()
		if err != nil || ttl != -1 {
			t.Fatalf("expiry=%v error=%v", ttl, err)
		}
	}
	if got, err := repo.GetPrice(ctx, "missing-"+first.AssetCode); err != nil || got != nil {
		t.Fatal("scalar miss", err)
	}
}

func TestCalculatorRedisNativeCollectionsAndValidation(t *testing.T) {
	ctx, repo, c, values := setup(t, 100)
	for _, size := range []int{1, 10, 100} {
		c.Reset()
		if err := repo.SaveMany(ctx, values[:size]); err != nil {
			t.Fatal(err)
		}
		assertWrite(t, c)
		codes := make([]string, size)
		for i := range codes {
			codes[i] = values[i].AssetCode
		}
		c.Reset()
		got, err := repo.GetPrices(ctx, append(codes, codes[0], "missing-"+codes[0]))
		if err != nil || len(got) != size || !reflect.DeepEqual(got[codes[0]], values[0]) {
			t.Fatal("native set or omission", err)
		}
		if c.Single.Load() != 1 || c.Pipelines.Load() != 0 {
			t.Fatal("set read used per-asset I/O")
		}
	}
	// Validate and serialize every result before submitting any command.
	invalid := append([]domain.Result{}, values[:2]...)
	invalid[0].RunID = "must-not-save"
	invalid[1].Decisions = []domain.QuoteDecision{{Quote: enginedomain.Quote{Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Raw: json.RawMessage(`invalid`)}}}}}
	c.Reset()
	if err := repo.SaveMany(ctx, invalid); err == nil {
		t.Fatal("malformed trace accepted")
	}
	if c.Single.Load() != 0 || c.Pipelines.Load() != 0 {
		t.Fatal("serialization failed after I/O")
	}
	got, err := repo.GetPrice(ctx, values[0].AssetCode)
	if err != nil || got.RunID != "first" {
		t.Fatal("partially submitted invalid batch", err)
	}
	c.Reset()
	if err := repo.SaveMany(ctx, []domain.Result{values[0], values[0]}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("duplicate identity", err)
	}
	if c.Single.Load() != 0 || c.Pipelines.Load() != 0 {
		t.Fatal("duplicate identity reached Redis")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Save(canceled, values[0]); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
	c.Reset()
	if got, err := repo.GetPrices(ctx, nil); err != nil || len(got) != 0 {
		t.Fatal(err)
	}
	if err := repo.SaveMany(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if c.Single.Load() != 0 || c.Pipelines.Load() != 0 {
		t.Fatal("empty set performed I/O")
	}
}

func TestCalculatorRedisMixedOutcomesAndCompleteReads(t *testing.T) {
	ctx, repo, _, values := setup(t, 2)
	if err := repo.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	original := values[0]
	values[0].RunID, values[0].Status, values[0].Amounts = "unavailable", domain.StatusUnavailable, money.Amounts{}
	values[0].Error = &domain.Failure{Kind: "no_valid_quote", Message: "no eligible source"}
	values[1].RunID = "new-success"
	if err := repo.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	codes := []string{values[0].AssetCode, values[1].AssetCode}
	latest, err := repo.GetLatestRuns(ctx, codes)
	if err != nil || len(latest) != 2 || !reflect.DeepEqual(latest[codes[0]], values[0]) || latest[codes[1]].RunID != "new-success" {
		t.Fatal("independent batch outcomes lost", err)
	}
	all, err := repo.GetAllPrices(ctx)
	if err != nil || !reflect.DeepEqual(all[codes[0]], original) || all[codes[1]].RunID != "new-success" {
		t.Fatal("complete cached-price read changed or lost outcomes", err)
	}
}
