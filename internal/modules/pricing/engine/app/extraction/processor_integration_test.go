//go:build integration

package extraction_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/httpgateway"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type bodyObserver struct {
	http.RoundTripper
	closed atomic.Int64
}
type closedBody struct {
	io.ReadCloser
	owner *bodyObserver
}

func (b closedBody) Close() error { err := b.ReadCloser.Close(); b.owner.closed.Add(1); return err }
func (o *bodyObserver) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := o.RoundTripper.RoundTrip(r)
	if err == nil {
		response.Body = closedBody{ReadCloser: response.Body, owner: o}
	}
	return response, err
}

func TestConfigurationHTTPAndExtractionShareOneResponse(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if pool.Stat().AcquiredConns() != 0 || r.Header.Get("Authorization") != "Bearer current-token" {
			t.Error("HTTP retained SQL resources or lost credentials")
		}
		io.WriteString(w, `{"price":123456.99,"buy":123450.01,"fee":10.5}`)
	}))
	defer server.Close()
	request := httpconfig.Request{Method: "GET", URL: server.URL, Timeout: time.Second,
		Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}}}
	if _, err := pool.Exec(ctx, `WITH g AS (
 INSERT INTO source_groups (title,code) VALUES ('Domestic','DOMESTIC') RETURNING id
 ), p AS (
 INSERT INTO providers (group_id,title,code,credentials)
 SELECT id,'Provider','PROVIDER','{"token":"current-token"}'::jsonb FROM g RETURNING id
 ), a AS (
 INSERT INTO assets (title,code) VALUES ('Gold','GOLD') RETURNING id
 ), s AS (
 INSERT INTO symbols (asset_id,title,code,currency) SELECT id,'Gold','GOLD','rial' FROM a RETURNING id
 ), f AS (
 INSERT INTO fetchers (provider_id,title,code,request,poll_interval_ns)
 SELECT id,'Request','REQUEST',$1::jsonb,5000000000 FROM p RETURNING id
 ) INSERT INTO extractors (fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Quote ' || n,'QUOTE_' || n,'json',
 '{"Price":{"Path":"$.price","OnMissing":"error"},"BuyPrice":{"Path":"$.buy","OnMissing":"error"},
 "SellPrice":{"Path":"$.sell","OnMissing":"market_closed"},"Fee":{"Path":"$.fee","OnMissing":"omit"}}'::jsonb
 FROM f CROSS JOIN s CROSS JOIN generate_series(1,125) AS n`, request); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	inputs, err := (enginestore.Repository{DB: pool}).GetActive(ctx)
	if err != nil || len(inputs) != 1 || len(inputs[0].Extractors) != 125 || counter.Count.Load() != 2 {
		t.Fatalf("configuration: fetchers=%d queries=%d error=%v", len(inputs), counter.Count.Load(), err)
	}
	client := *server.Client()
	observer := &bodyObserver{RoundTripper: client.Transport}
	client.Transport = observer
	executor := execution.Executor{Gateway: httpgateway.Client{HTTP: &client, MaxResponseBytes: 4096}}
	fetched, err := executor.Execute(ctx, "read-fetch-extract", inputs[0])
	if err != nil || observer.closed.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("HTTP phase: closed=%d error=%v", observer.closed.Load(), err)
	}
	var processor extraction.Processor
	quotes, err := processor.Extract(ctx, inputs[0], fetched.Run, fetched.Response)
	if err != nil || len(quotes) != 125 || calls.Load() != 1 || counter.Count.Load() != 2 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("extraction: quotes=%d HTTP=%d queries=%d error=%v", len(quotes), calls.Load(), counter.Count.Load(), err)
	}
	for i, result := range quotes {
		fields := result.Quote.Fields
		if result.Err != nil || result.Quote.Status != domain.ExtractorSuccess || result.Quote.SymbolCode != "GOLD" ||
			result.Quote.ExtractorCode != inputs[0].Extractors[i].Code || !result.Quote.ObservedAt.Equal(fetched.Run.FinishedAt) ||
			*fields.Price.Value != 123456 || *fields.BuyPrice.Value != 123450 || *fields.Fee.Value != 10 ||
			fields.SellPrice.Status != domain.FieldMarketClosed || fields.SellPrice.Value != nil || string(fields.Price.Raw) != "123456.99" {
			t.Fatalf("quote identity/values/closure/raw data lost: index=%d error=%v", i, result.Err)
		}
	}
}
