//go:build integration

package seed_test

import (
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	loginvalidation "github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/validation"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	loginstore "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/seed"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestPrivateSourceTemplatesStayInactiveAndHonorClosedMarket(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	if _, err := seed.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM providers WHERE code='mirrokni' AND NOT is_active AND credentials IS NULL").Scan(&providerID); err != nil {
		t.Fatal("private source enabled without operator credentials", err)
	}
	login, err := (loginstore.Repository{DB: pool}).GetByProviderID(ctx, providerID)
	if err != nil || login == nil || login.IsActive {
		t.Fatalf("private login must be an inactive template: %v", err)
	}
	if err := loginvalidation.Configuration(logindomain.Configuration{IsActive: login.IsActive, Inputs: login.Inputs, Steps: login.Steps, Outputs: login.Outputs, AutoLogin: login.AutoLogin}); err != nil {
		t.Fatal(err)
	}
	for _, value := range login.Inputs {
		if value != "" {
			t.Fatal("seed shipped a credential or account identity")
		}
	}
	// Enable only inside this isolated test. This does not authenticate or call
	// the provider; the native engine reads the persisted declaration.
	if _, err := pool.Exec(ctx, "UPDATE providers SET is_active=TRUE WHERE code='talaland'"); err != nil {
		t.Fatal(err)
	}
	var fetcherID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM fetchers WHERE code='talaland_abshode_hazer'").Scan(&fetcherID); err != nil {
		t.Fatal(err)
	}
	cfg, err := (enginestore.Repository{DB: pool}).GetByFetcherID(ctx, fetcherID)
	if err != nil || cfg == nil || len(cfg.Extractors) != 1 {
		t.Fatalf("private aggregate: %+v, %v", cfg, err)
	}
	var processor extraction.Processor
	for _, test := range []struct {
		body string
		want enginedomain.ExtractorStatus
	}{
		{`{"hasError":false,"result":{"marketIsOpen":true,"askPrice":106580000,"bidPrice":106000000}}`, enginedomain.ExtractorSuccess},
		{`{"hasError":false,"result":{"marketIsOpen":false,"askPrice":106580000,"bidPrice":106000000}}`, enginedomain.ExtractorMarketClosed},
		{`{"hasError":true,"result":null}`, enginedomain.ExtractorMarketClosed},
	} {
		results, err := processor.Extract(ctx, *cfg, enginedomain.FetcherRun{RunID: "private-fixture", Status: enginedomain.FetcherSuccess, FinishedAt: observationTime}, enginedomain.Response{Body: []byte(test.body)})
		if err != nil || len(results) != 1 || results[0].Err != nil || results[0].Quote.Status != test.want {
			t.Fatalf("supplier open/closed/unavailable mapping mismatch: %+v, %v", results, err)
		}
		if test.want == enginedomain.ExtractorSuccess && (results[0].Quote.Fields.Price.Value == nil || *results[0].Quote.Fields.Price.Value != 106580000) {
			t.Fatal("open supplier quote lost its price")
		}
	}
}
