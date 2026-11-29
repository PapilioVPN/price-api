//go:build integration

package postgres_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type fixture struct {
	ctx                          context.Context
	pool                         *pgxpool.Pool
	counter                      *testutil.QueryCounter
	repository                   enginestore.Repository
	groupID, providerID, assetID int64
	fetcherID, symbolID          int64
	request                      httpconfig.Request
	fields                       extractordomain.Fields
}

func configurationFixture(t *testing.T) fixture {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	body := `{"market":"gold","token":{{json .Credentials.token}}}`
	f := fixture{ctx: ctx, pool: pool, counter: counter, repository: enginestore.Repository{DB: pool},
		request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/{{path .Credentials.account}}/quotes",
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}, "X-Value": {"one", "two"},
				"Cookie": {"session={{.Credentials.session}}"}},
			Query: url.Values{"market": {"gold", "silver"}}, Body: &body, Timeout: 3500 * time.Millisecond},
		fields: extractordomain.Fields{
			Price:     &extractordomain.Field{Path: "$.price", OnMissing: extractordomain.MissingError},
			BuyPrice:  &extractordomain.Field{Path: "$.buy", OnMissing: extractordomain.MissingMarketClosed},
			SellPrice: &extractordomain.Field{Path: "$.sell", OnMissing: extractordomain.MissingError},
			Fee:       &extractordomain.Field{Path: "$.fee", OnMissing: extractordomain.MissingOmit},
		}}
	if err := pool.QueryRow(ctx, `INSERT INTO source_groups (title, code)
 VALUES ('Domestic', 'نقد') RETURNING id`).Scan(&f.groupID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO providers (group_id, title, code, credentials)
 VALUES ($1, 'Provider', 'Provider/%', '{"token":"test-token","account":"test account","session":"test-session"}')
 RETURNING id`, f.groupID).Scan(&f.providerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id`).Scan(&f.assetID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
 VALUES ($1, 'Gold', 'Gold/%', 'rial') RETURNING id`, f.assetID).Scan(&f.symbolID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 VALUES ($1, 'Request', 'Request/%', $2, 5000000000) RETURNING id`, f.providerID, f.request).Scan(&f.fetcherID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
 VALUES ($1, $2, 'Quotes', 'Mapping/%', 'json', $3)`, f.fetcherID, f.symbolID, f.fields); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return f
}

func (f fixture) queries(t *testing.T, want int64) {
	t.Helper()
	if got := f.counter.Count.Load(); got != want || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, f.pool.Stat().AcquiredConns())
	}
}

func TestSingleConfigurationAndFreshCredentials(t *testing.T) {
	f := configurationFixture(t)
	got, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
	if err != nil || got == nil {
		t.Fatalf("read: found=%v error=%v", got != nil, err)
	}
	f.queries(t, 2)
	if got.ID != f.fetcherID || got.ProviderID != f.providerID || got.Code != "Request/%" ||
		got.ProviderCode != "Provider/%" || got.GroupCode != "نقد" || got.UpdatedAt.IsZero() ||
		!reflect.DeepEqual(got.Request, f.request) || !reflect.DeepEqual(got.Credentials,
		map[string]string{"token": "test-token", "account": "test account", "session": "test-session"}) {
		t.Fatal("request, exact identities, revision or credentials were lost")
	}
	if len(got.Extractors) != 1 {
		t.Fatalf("extractors=%d want=1", len(got.Extractors))
	}
	mapping := got.Extractors[0]
	if mapping.ID <= 0 || mapping.FetcherID != f.fetcherID || mapping.Code != "Mapping/%" ||
		mapping.SymbolCode != "Gold/%" || mapping.Currency != "rial" || mapping.Format != "json" ||
		mapping.UpdatedAt.IsZero() || !reflect.DeepEqual(mapping.Fields, f.fields) {
		t.Fatal("mapping identity, currency, paths or missing actions were lost")
	}
	for _, credentials := range []map[string]string{{"token": "replaced"}, {}, nil} {
		if _, err := f.pool.Exec(f.ctx, `UPDATE providers SET credentials=$2 WHERE id=$1`, f.providerID, credentials); err != nil {
			t.Fatal(err)
		}
		f.counter.Count.Store(0)
		current, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
		if err != nil || current == nil || !reflect.DeepEqual(current.Credentials, credentials) ||
			!reflect.DeepEqual(current.Request, f.request) {
			t.Fatalf("credential replacement/clearing was not observed: %v", err)
		}
		f.queries(t, 2)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE fetchers SET request = jsonb_set(request, '{URL}', '"https://example.invalid/updated"'),
 updated_at=clock_timestamp() WHERE id=$1`, f.fetcherID); err != nil {
		t.Fatal(err)
	}
	current, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
	if err != nil || current == nil || current.Request.URL != "https://example.invalid/updated" ||
		!current.UpdatedAt.After(got.UpdatedAt) {
		t.Fatalf("configuration update was not observed: %v", err)
	}
}

func TestConfigurationEligibility(t *testing.T) {
	f := configurationFixture(t)
	for _, table := range []string{"fetchers", "providers", "source_groups"} {
		t.Run(table, func(t *testing.T) {
			if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=false"); err != nil {
				t.Fatal(err)
			}
			f.counter.Count.Store(0)
			got, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
			if err != nil || got != nil {
				t.Fatalf("inactive input should not execute: found=%v error=%v", got != nil, err)
			}
			f.queries(t, 1)
			for _, read := range []func() ([]domain.FetcherConfiguration, error){
				func() ([]domain.FetcherConfiguration, error) { return f.repository.GetActive(f.ctx) },
				func() ([]domain.FetcherConfiguration, error) {
					return f.repository.GetByFetcherIDs(f.ctx, []int64{f.fetcherID})
				},
				func() ([]domain.FetcherConfiguration, error) {
					return f.repository.GetByProviderID(f.ctx, f.providerID)
				},
			} {
				f.counter.Count.Store(0)
				items, err := read()
				if err != nil || items == nil || len(items) != 0 {
					t.Fatalf("inactive collection: count=%d error=%v", len(items), err)
				}
				f.queries(t, 1)
			}
			if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=true"); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, table := range []string{"extractors", "symbols"} {
		if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=false"); err != nil {
			t.Fatal(err)
		}
		f.counter.Count.Store(0)
		got, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
		if err != nil || got == nil || got.Extractors == nil || len(got.Extractors) != 0 {
			t.Fatalf("%s inactivity: found=%v error=%v", table, got != nil, err)
		}
		f.queries(t, 2)
		items, err := f.repository.GetActive(f.ctx)
		if err != nil || len(items) != 1 || items[0].Extractors == nil || len(items[0].Extractors) != 0 {
			t.Fatalf("%s inactive mapping remained in collection: %v", table, err)
		}
		if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=true"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigurationKeepsIndependentMappingFormatsAndCurrencies(t *testing.T) {
	f := configurationFixture(t)
	var usdSymbolID int64
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO symbols (asset_id, title, code, currency)
 VALUES ($1, 'Global gold', 'GOLD_USD', 'usd') RETURNING id`, f.assetID).Scan(&usdSymbolID); err != nil {
		t.Fatal(err)
	}
	xmlFields := extractordomain.Fields{Price: &extractordomain.Field{Path: "/quotes/price", OnMissing: extractordomain.MissingOmit}}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
 VALUES ($1, $2, 'XML price', 'XML', true, 'xml', $3),
        ($1, $2, 'Inactive mapping', 'INACTIVE', false, 'xml', $3)`, f.fetcherID, usdSymbolID, xmlFields); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `WITH s AS (
 INSERT INTO symbols (asset_id, title, code, currency, is_active)
 VALUES ($1, 'Inactive symbol', 'INACTIVE', 'usd', false) RETURNING id
 ) INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
 SELECT $2, id, 'Hidden price', 'HIDDEN', 'xml', $3 FROM s`, f.assetID, f.fetcherID, xmlFields); err != nil {
		t.Fatal(err)
	}
	f.counter.Count.Store(0)
	got, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
	if err != nil || got == nil || len(got.Extractors) != 2 {
		t.Fatalf("valid mappings were dropped or inactive mappings included: %v", err)
	}
	f.queries(t, 2)
	if got.Extractors[0].Currency != "rial" || got.Extractors[0].Code != "Mapping/%" ||
		got.Extractors[1].Code != "XML" || got.Extractors[1].Currency != "usd" ||
		got.Extractors[1].SymbolCode != "GOLD_USD" || got.Extractors[1].Format != "xml" ||
		!reflect.DeepEqual(got.Extractors[1].Fields, xmlFields) {
		t.Fatal("independent format/currency/path or omitted fields were changed")
	}
	f.counter.Count.Store(0)
	items, err := f.repository.GetActive(f.ctx)
	if err != nil || len(items) != 1 || !reflect.DeepEqual(items[0], *got) {
		t.Fatalf("single and native collection disagree on eligible mappings: %v", err)
	}
	f.queries(t, 2)
}
