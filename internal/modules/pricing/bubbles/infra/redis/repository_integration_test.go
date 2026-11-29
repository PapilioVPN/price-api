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

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func setup(t *testing.T, count int) (context.Context, Repository, *testutil.RedisCounter, []domain.Result) {
	t.Helper()
	ctx, client, counter := testutil.Redis(t)
	prefix := uuid.NewString()
	values, codes := make([]domain.Result, count), make([]string, count)
	for i := range values {
		codes[i] = fmt.Sprintf("%s-%d", prefix, i)
		price := int64(math.MinInt64)
		values[i] = domain.Result{RunID: "first", BubbleCode: codes[i], Status: domain.StatusSuccess, Currency: "rial", Price: &price,
			Settings: domain.Settings{BubbleCode: codes[i]}, Reference: &calculatordomain.Result{
				Decisions: []calculatordomain.QuoteDecision{{Quote: enginedomain.Quote{Fields: enginedomain.Fields{
					Price: &enginedomain.FieldResult{Raw: json.RawMessage(`9223372036854775807.9`)}}}}}}}
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for _, key := range []string{pricesKey, runsKey} {
			if err := client.HDel(cleanup, key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	return ctx, Repository{Client: client}, counter, values
}

func assertWrite(t *testing.T, counter *testutil.RedisCounter) {
	t.Helper()
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 1 || counter.Transactions.Load() != 1 {
		t.Fatal("write was not one native transaction pipeline")
	}
}

func TestBubbleRedisLatestAttemptAndLastSuccessfulPrice(t *testing.T) {
	ctx, repo, counter, values := setup(t, 1)
	first := values[0]
	if err := repo.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	assertWrite(t, counter)
	got, err := repo.GetPrice(ctx, first.BubbleCode)
	if err != nil || !reflect.DeepEqual(got, &first) {
		t.Fatal("int64 precision or trace lost", err)
	}
	failed := first
	failed.RunID, failed.Status, failed.Price = "failed", domain.StatusUnavailable, nil
	failed.Error = &domain.Failure{Kind: "reference_price_unavailable", Message: "no valid reference"}
	counter.Reset()
	if err := repo.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	assertWrite(t, counter)
	got, err = repo.GetPrice(ctx, first.BubbleCode)
	if err != nil || !reflect.DeepEqual(got, &first) {
		t.Fatal("failed attempt replaced successful price", err)
	}
	latest, err := repo.GetLatestRun(ctx, first.BubbleCode)
	if err != nil || !reflect.DeepEqual(latest, &failed) {
		t.Fatal("latest attempt lost", err)
	}
	// A subsequent success replaces the complete value.
	replacement := first
	price := int64(0)
	replacement.RunID, replacement.Price, replacement.Reference = "replacement", &price, nil
	if err := repo.Save(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetPrice(ctx, first.BubbleCode)
	if err != nil || !reflect.DeepEqual(got, &replacement) {
		t.Fatal("replacement merged stale fields or lost present zero", err)
	}
	for _, key := range []string{pricesKey, runsKey} {
		if ttl, err := repo.Client.TTL(ctx, key).Result(); err != nil || ttl != -1 {
			t.Fatal("unexpected expiry", ttl, err)
		}
	}
	if got, err := repo.GetPrice(ctx, "missing-"+first.BubbleCode); err != nil || got != nil {
		t.Fatal("scalar miss", err)
	}
}

func TestBubbleRedisNativeSetsAndPreflight(t *testing.T) {
	ctx, repo, counter, values := setup(t, 123)
	codes := make([]string, len(values))
	for i, value := range values {
		codes[i] = value.BubbleCode
	}
	for _, size := range []int{1, 10, 100, 123} {
		counter.Reset()
		if err := repo.SaveMany(ctx, values[:size]); err != nil {
			t.Fatal(err)
		}
		assertWrite(t, counter)
		counter.Reset()
		got, err := repo.GetPrices(ctx, append(append([]string{}, codes[:size]...), codes[0], "missing"))
		if err != nil || len(got) != size || !reflect.DeepEqual(got[codes[0]], values[0]) || counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
			t.Fatal("native set read", size, err)
		}
	}
	failed := values[0]
	failed.RunID, failed.Status, failed.Price = "error", domain.StatusError, nil
	failed.Error = &domain.Failure{Kind: "amount_overflow", Message: "overflow"}
	if err := repo.SaveMany(ctx, []domain.Result{failed, values[1]}); err != nil {
		t.Fatal(err)
	}
	latest, err := repo.GetLatestRuns(ctx, codes[:2])
	if err != nil || !reflect.DeepEqual(latest[codes[0]], failed) || !reflect.DeepEqual(latest[codes[1]], values[1]) {
		t.Fatal("mixed attempts lost", err)
	}
	all, err := repo.GetAllPrices(ctx)
	if err != nil || !reflect.DeepEqual(all[codes[0]], values[0]) || !reflect.DeepEqual(all[codes[122]], values[122]) {
		t.Fatal("complete cached prices lost", err)
	}
	invalid := values[1]
	invalid.Reference = &calculatordomain.Result{Decisions: []calculatordomain.QuoteDecision{{Quote: enginedomain.Quote{
		Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Raw: json.RawMessage(`invalid`)}}}}}}
	counter.Reset()
	if err := repo.SaveMany(ctx, []domain.Result{values[0], invalid}); err == nil {
		t.Fatal("invalid trace accepted")
	}
	if err := repo.SaveMany(ctx, []domain.Result{values[0], values[0]}); !errors.Is(err, domain.ErrInvalidRun) {
		t.Fatal("duplicate codes accepted", err)
	}
	if err := repo.SaveMany(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetPrices(ctx, nil); err != nil || len(got) != 0 {
		t.Fatal(err)
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("preflight/empty input performed I/O")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Save(canceled, values[0]); !errors.Is(err, context.Canceled) {
		t.Fatal("scalar cancellation lost", err)
	}
	if err := repo.SaveMany(canceled, values); !errors.Is(err, context.Canceled) {
		t.Fatal("batch cancellation lost", err)
	}
}

func TestBubbleRedisCorruptValuesAreErrors(t *testing.T) {
	ctx, repo, _, values := setup(t, 1)
	code := values[0].BubbleCode
	for _, encoded := range []string{`{broken`, `{"BubbleCode":"another-code"}`} {
		if err := repo.Client.HSet(ctx, pricesKey, code, encoded).Err(); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.GetPrice(ctx, code); err == nil {
			t.Fatal("corrupt scalar accepted")
		}
		if _, err := repo.GetPrices(ctx, []string{code}); err == nil {
			t.Fatal("corrupt set accepted")
		}
	}
}
