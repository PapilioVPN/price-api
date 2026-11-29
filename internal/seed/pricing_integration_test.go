//go:build integration

package seed_test

import (
	"encoding/json"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
	conversioncalc "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/calculation"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	conversionstore "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	extractorvalidation "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/validation"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/seed"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestSeededSourcesProduceCorrectlyNormalizedPrices(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	if _, err := seed.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	configurations, err := (enginestore.Repository{DB: pool}).GetActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("configuration read retained connection before extraction")
	}
	fixtures := responses(t)
	quotes := map[string][]enginedomain.Quote{}
	var processor extraction.Processor
	status := 200
	for _, cfg := range configurations {
		if field, err := httpconfig.Validate(cfg.Request); err != nil {
			t.Fatalf("%s invalid request %s: %v", cfg.Code, field, err)
		}
		fixture, ok := fixtures[cfg.Code]
		if !ok {
			t.Fatalf("active source has no verified response fixture: %s", cfg.Code)
		}
		body := []byte(fixture)
		if len(fixture) > 0 && fixture[0] == '"' {
			var text string
			if err := json.Unmarshal(fixture, &text); err != nil {
				t.Fatal(err)
			}
			body = []byte(text)
		}
		for _, mapping := range cfg.Extractors {
			if err := extractorvalidation.Create(extractordomain.CreateInput{Code: mapping.Code, Title: mapping.Code, FetcherID: cfg.ID, SymbolID: mapping.SymbolID, Format: mapping.Format, Fields: mapping.Fields}); err != nil {
				t.Fatalf("%s invalid mapping: %v", mapping.Code, err)
			}
		}
		results, err := processor.Extract(ctx, cfg, enginedomain.FetcherRun{RunID: "seed-fixture", Status: enginedomain.FetcherSuccess, HTTPStatusCode: &status, FinishedAt: observationTime}, enginedomain.Response{Body: body})
		if err != nil || len(results) != len(cfg.Extractors) {
			t.Fatalf("%s extraction: %v", cfg.Code, err)
		}
		for _, result := range results {
			if result.Err != nil || result.Quote.Fields.Price == nil || result.Quote.Fields.Price.Value == nil || *result.Quote.Fields.Price.Value <= 0 {
				t.Fatalf("%s failed to produce its configured price: %+v", cfg.Code, result)
			}
			quotes[result.Quote.SymbolCode] = append(quotes[result.Quote.SymbolCode], result.Quote)
		}
	}
	var usdID, goldID int64
	if err := pool.QueryRow(ctx, `SELECT (SELECT id FROM assets WHERE code='usd'),(SELECT id FROM assets WHERE code='gold18')`).Scan(&usdID, &goldID); err != nil {
		t.Fatal(err)
	}
	repository := pricestore.Repository{DB: pool}
	usdConfig, err := repository.GetByAssetID(ctx, usdID)
	if err != nil {
		t.Fatal(err)
	}
	usd := calculation.Calculate("seed-usd", observationTime, *usdConfig, quotes, nil)
	if usd.Status != pricedomain.StatusSuccess || usd.Amounts.Price == nil || *usd.Amounts.Price != 2670550 {
		t.Fatalf("USD unit mismatch or USDT mixed into cash dollar: %+v", usd)
	}
	goldConfig, err := repository.GetByAssetID(ctx, goldID)
	if err != nil {
		t.Fatal(err)
	}
	gold := calculation.Calculate("seed-gold", observationTime, *goldConfig, quotes, map[string]pricedomain.Result{"usd": usd})
	if gold.Status != pricedomain.StatusSuccess || gold.GroupCode != "iran_market" || gold.Amounts.Price == nil || *gold.Amounts.Price != 245652200 {
		t.Fatalf("domestic gold selection/scaling mismatch: %+v", gold)
	}
	// World values must actually consume the named cached USD asset. Published
	// dollars are integer-truncated by extraction, then normalized exactly once.
	var ounceID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM symbols WHERE code='xau_ounce'").Scan(&ounceID); err != nil {
		t.Fatal(err)
	}
	policy, err := (conversionstore.Repository{DB: pool}).GetBySymbolID(ctx, ounceID)
	if err != nil {
		t.Fatal(err)
	}
	converter, err := conversioncalc.Prepare(*policy)
	if err != nil {
		t.Fatal(err)
	}
	input := quotes["xau_ounce"][0]
	_, err = converter.Convert(conversiondomain.ConversionInput{SymbolCode: "xau_ounce", Currency: input.Currency}, nil)
	if err == nil {
		t.Fatal("international price silently ignored missing USD cache")
	}
	converted, err := converter.Convert(conversiondomain.ConversionInput{SymbolCode: "xau_ounce", Currency: input.Currency, Amounts: money.Amounts{Price: input.Fields.Price.Value}}, &conversiondomain.ExchangeRate{AssetCode: "usd", Price: *usd.Amounts.Price, ObservedAt: observationTime})
	if err != nil || converted.Amounts.Price == nil || *converted.Amounts.Price < 240000000 || *converted.Amounts.Price > 250000000 {
		t.Fatalf("ounce conversion lost whole-dollar scale, purity or gram denominator: %+v, %v", converted, err)
	}
}
