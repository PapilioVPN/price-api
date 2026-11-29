//go:build integration

package pipelines_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

func TestDerivationPipelineScalarAndNativeSets(t *testing.T) {
	f := newFixture(t, 123)
	one, err := f.single.Run(f.ctx, "scalar", f.codes[0])
	if err != nil {
		t.Fatal(err)
	}
	f.assertIO(t, 1, 1, 1)
	assertPrice(t, one)
	saved, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(saved, &one) {
		t.Fatal("saved scalar trace changed", err)
	}
	for _, size := range []int{1, 10, 100} {
		f.reset()
		values, err := f.collection.RunByCodes(f.ctx, "set", append(append([]string{}, f.codes[:size]...), f.codes[0], "missing"))
		if err != nil || len(values) != size {
			t.Fatal("native set", size, len(values), err)
		}
		f.assertIO(t, 1, 1, 1)
		for _, v := range values {
			assertPrice(t, v)
		}
	}
	for _, run := range []func() ([]pricedomain.Result, error){func() ([]pricedomain.Result, error) { return f.collection.RunBySourceCode(f.ctx, "source", f.source) }, func() ([]pricedomain.Result, error) {
		return f.collection.RunBySourceCodes(f.ctx, "sources", []string{f.source, f.source, "missing"})
	}, func() ([]pricedomain.Result, error) { return f.collection.RunActive(f.ctx, "active") }} {
		f.reset()
		values, err := run()
		if err != nil || len(values) != 123 {
			t.Fatal("aggregate was paginated", len(values), err)
		}
		f.assertIO(t, 1, 1, 1)
	}
	f.reset()
	if values, err := f.collection.RunByCodes(f.ctx, "empty", nil); err != nil || values == nil || len(values) != 0 {
		t.Fatal("empty set", err)
	}
	f.assertIO(t, 0, 0, 0)
}
func TestDerivationPipelineUnavailableRetainsPriceAndReadsFreshPolicy(t *testing.T) {
	f := newFixture(t, 1)
	first, err := f.single.Run(f.ctx, "first", f.codes[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := f.cache.HDel(f.ctx, "assets:price", f.source).Err(); err != nil {
		t.Fatal(err)
	}
	latest, err := f.single.Run(f.ctx, "missing", f.codes[0])
	if err != nil || latest.Status != pricedomain.StatusUnavailable || latest.Derivation == nil {
		t.Fatal("unavailability", err, latest)
	}
	saved, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(saved, &first) {
		t.Fatal("failed attempt replaced success", err)
	}
	attempt, err := f.prices.GetLatestRun(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(attempt, &latest) {
		t.Fatal("latest attempt lost", err)
	}
	source := *first.Derivation.Source
	if err := f.prices.Save(f.ctx, source); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_derivations SET multiplier='2',rounding_increment=1 WHERE asset_code=$1", f.codes[0]); err != nil {
		t.Fatal(err)
	}
	changed, err := f.single.Run(f.ctx, "changed", f.codes[0])
	if err != nil || changed.Amounts.Price == nil || *changed.Amounts.Price != 20000000 || changed.Derivation.Configuration.Multiplier != "2" {
		t.Fatal("stale policy", err)
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE assets SET is_active=FALSE WHERE code=$1", f.codes[0]); err != nil {
		t.Fatal(err)
	}
	f.reset()
	if _, err := f.single.Run(f.ctx, "disabled", f.codes[0]); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("inactive destination executed", err)
	}
	f.assertIO(t, 1, 0, 0)
	f.reset()
	values, err := f.collection.RunBySourceCode(f.ctx, "disabled-set", f.source)
	if err != nil || len(values) != 0 {
		t.Fatal("inactive collection", err)
	}
	f.assertIO(t, 1, 0, 0)
}
func TestDerivationPipelineCancellationAndStorageFailure(t *testing.T) {
	f := newFixture(t, 1)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := f.single.Run(ctx, "canceled", f.codes[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.assertIO(t, 0, 0, 0)
	if _, err := f.collection.RunByCodes(ctx, "canceled", f.codes); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.assertIO(t, 0, 0, 0)
	if _, err := f.pool.Exec(f.ctx, "ALTER TABLE asset_derivations RENAME TO unavailable"); err != nil {
		t.Fatal(err)
	}
	f.reset()
	if _, err := f.single.Run(f.ctx, "sql-failure", f.codes[0]); err == nil {
		t.Fatal("SQL failure hidden")
	}
	f.assertIO(t, 1, 0, 0)
}
