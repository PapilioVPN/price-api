//go:build integration

package postgres_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestBubbleExecutionConfigurationSelectedChildrenAndNativeFailures(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	_, err := pool.Exec(ctx, `
		INSERT INTO assets(title,code) VALUES('Gold','GOLD'),('Other','OTHER');
		INSERT INTO bubbles(title,code) VALUES('Bubble','GOLD'),('Independent','ORPHAN');
		INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		VALUES('GOLD',ARRAY['XAU','MISSING_CONVERSION','FOREIGN','INACTIVE'],'median','[]'),('ORPHAN','{}','mean','[]');
		INSERT INTO symbols(asset_id,title,code,currency)
		SELECT id,'Ounce','XAU','usd' FROM assets WHERE code='GOLD';
		INSERT INTO symbols(asset_id,title,code,currency)
		SELECT id,'No conversion','MISSING_CONVERSION','rial' FROM assets WHERE code='GOLD';
		INSERT INTO symbols(asset_id,title,code,currency,is_active)
		SELECT id,'Inactive','INACTIVE','usd',false FROM assets WHERE code='GOLD';
		INSERT INTO symbols(asset_id,title,code,currency)
		SELECT id,'Foreign','FOREIGN','usd' FROM assets WHERE code='OTHER';
		INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','0.750','31.1034768','DOLLAR',100 FROM symbols WHERE code='XAU';
		INSERT INTO source_groups(title,code) VALUES('Group','world');
		INSERT INTO providers(group_id,title,code) SELECT id,'Provider','supplier' FROM source_groups;
		INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns) SELECT id,'Fetcher','request','{}',1 FROM providers;
		INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields)
		SELECT f.id,s.id,'Mapping','first','json','{}' FROM fetchers f CROSS JOIN symbols s WHERE s.code='XAU';
		INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields)
		SELECT fetcher_id,symbol_id,'Mapping','second','json','{}' FROM extractors WHERE code='first';
		INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields,is_active)
		SELECT fetcher_id,symbol_id,'Inactive','inactive','json','{}',false FROM extractors WHERE code='first';`)
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.Configurations{DB: pool}
	counter.Count.Store(0)
	value, err := repo.GetByCode(ctx, "GOLD")
	if err != nil || value == nil || len(value.Reference.Symbols) != 2 {
		t.Fatal("selected eligible symbol aggregate", value, err)
	}
	queries(t, pool, counter, 2)
	first, second := value.Reference.Symbols[0], value.Reference.Symbols[1]
	if first.Code != "XAU" || len(first.Extractors) != 2 || first.Extractors[0].ExtractorCode != "first" ||
		first.Extractors[1].ExtractorCode != "second" || first.Conversion == nil || first.Conversion.AssetCode != "GOLD" ||
		first.Conversion.Multiplier != "0.750" || first.Conversion.Divisor != "31.1034768" ||
		first.Conversion.ExchangeRateCode != "DOLLAR" || first.Conversion.RoundingIncrement != 100 ||
		second.Code != "MISSING_CONVERSION" || second.Conversion != nil || len(second.Extractors) != 0 {
		t.Fatal("conversion/children changed or missing children disappeared", value)
	}
	set, err := repo.GetByCodes(ctx, []string{"GOLD", "GOLD", "ORPHAN", "missing"})
	if err != nil || len(set) != 1 || !reflect.DeepEqual(set[0], *value) {
		t.Fatal("set eligibility or single/set parity", set, err)
	}
	queries(t, pool, counter, 2)
	if got, err := repo.GetByCode(ctx, "gold"); err != nil || got != nil {
		t.Fatal("exact code identity changed", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.GetByCode(ctx, "ORPHAN"); err != nil || got != nil {
		t.Fatal("missing matching asset remained executable", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.GetByCodes(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatal("empty set", err)
	}
	queries(t, pool, counter, 0)
	if _, err := pool.Exec(ctx, `UPDATE bubble_pricing_settings SET group_priorities='[{"GroupCode":1}]' WHERE bubble_code='GOLD'`); err != nil {
		t.Fatal(err)
	}
	var decoding *json.UnmarshalTypeError
	if _, err := repo.GetByCode(ctx, "GOLD"); !errors.As(err, &decoding) {
		t.Fatal("scalar scan cause lost", err)
	}
	if _, err := repo.GetByCodes(ctx, []string{"GOLD"}); !errors.As(err, &decoding) {
		t.Fatal("set scan cause lost", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("scan error retained connection")
	}
	if _, err := pool.Exec(ctx, `UPDATE bubble_pricing_settings SET group_priorities='[]'; ALTER TABLE symbol_conversions RENAME TO unavailable_conversions`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	var native *pgconn.PgError
	if _, err := repo.GetByCode(ctx, "GOLD"); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("child query cause lost", err)
	}
	queries(t, pool, counter, 2)
	if _, err := repo.GetActive(ctx); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("active child query cause lost", err)
	}
	queries(t, pool, counter, 2)
}
