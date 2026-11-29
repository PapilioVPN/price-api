//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestConversionServicesUseCatalogContextAndValidateRateDependency(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title,code) VALUES ('Gold','GOLD'),('Dollar','USD')"); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO symbols (asset_id,title,code,currency,is_active)
		SELECT id,'Ounce','XAU','usd',FALSE FROM assets WHERE code='GOLD' RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	single := services.Single{Repository: postgres.Repository{DB: pool}}
	input := domain.Configuration{ToCurrency: "rial", Multiplier: "0.750", Divisor: "31.1034768", ExchangeRateCode: "USD", RoundingIncrement: 100}
	counter.Count.Store(0)
	saved, err := single.Save(ctx, id, input)
	if err != nil || saved.FromCurrency != "usd" || saved.SymbolCode != "XAU" || saved.AssetCode != "GOLD" || counter.Count.Load() != 3 {
		t.Fatalf("save context/dependency: %+v, %v queries=%d", saved, err, counter.Count.Load())
	}
	prepared, err := calculation.Prepare(saved)
	if err != nil {
		t.Fatal(err)
	}
	priced, err := prepared.Convert(domain.ConversionInput{SymbolCode: "XAU", Currency: "usd", Amounts: money.Amounts{Price: new(int64(230000))}},
		&domain.ExchangeRate{AssetCode: "USD", Price: 1000000})
	if err != nil || priced.Amounts.Price == nil || *priced.Amounts.Price != 55460000 {
		t.Fatalf("stored definition cannot price with its dependency: %+v, %v", priced, err)
	}
	for _, test := range []struct {
		name    string
		change  func(*domain.Configuration)
		queries int64
	}{
		{"currency", func(p *domain.Configuration) { p.ToCurrency = "other" }, 0},
		{"missing multiplier", func(p *domain.Configuration) { p.Multiplier = "" }, 0},
		{"expression", func(p *domain.Configuration) { p.Multiplier = "price * 2" }, 0},
		{"exponent", func(p *domain.Configuration) { p.Multiplier = "1e999999" }, 0},
		{"zero multiplier", func(p *domain.Configuration) { p.Multiplier = "0" }, 1},
		{"negative divisor", func(p *domain.Configuration) { p.Divisor = "-1" }, 1},
		{"zero divisor", func(p *domain.Configuration) { p.Divisor = "0" }, 1},
		{"quantum", func(p *domain.Configuration) { p.RoundingIncrement = 0 }, 0},
		{"missing rate", func(p *domain.Configuration) { p.ExchangeRateCode = "" }, 1},
		{"blank rate", func(p *domain.Configuration) { p.ExchangeRateCode = " " }, 0},
		{"long rate", func(p *domain.Configuration) { p.ExchangeRateCode = strings.Repeat("a", 56) }, 0},
		{"unused rate", func(p *domain.Configuration) { p.ToCurrency = "usd" }, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := input
			test.change(&invalid)
			counter.Count.Store(0)
			if _, err := single.Save(ctx, id, invalid); !errors.Is(err, domain.ErrInvalidInput) || counter.Count.Load() != test.queries {
				t.Fatalf("invalid configuration: %v queries=%d want=%d", err, counter.Count.Load(), test.queries)
			}
		})
	}
	missingRate := input
	missingRate.ExchangeRateCode = "usd"
	if _, err := single.Save(ctx, id, missingRate); !errors.Is(err, domain.ErrExchangeRateNotFound) {
		t.Fatalf("missing exact rate reference: %v", err)
	}
	if after, err := single.GetBySymbolID(ctx, id); err != nil || !reflect.DeepEqual(saved, after) {
		t.Fatalf("failed replacement changed data: %+v, %v", after, err)
	}
	if _, err := single.Save(ctx, id+1000, input); !errors.Is(err, domain.ErrSymbolNotFound) {
		t.Fatalf("missing symbol: %v", err)
	}
	// A same-currency conversion has no implicit USD dependency.
	input.ToCurrency, input.ExchangeRateCode = "usd", ""
	counter.Count.Store(0)
	if value, err := single.Save(ctx, id, input); err != nil || value.ExchangeRateCode != "" || counter.Count.Load() != 2 {
		t.Fatalf("clear currency dependency: %+v, %v queries=%d", value, err, counter.Count.Load())
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := single.GetBySymbolID(canceled, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if _, err := single.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := single.GetBySymbolID(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing settings: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a connection")
	}
}
