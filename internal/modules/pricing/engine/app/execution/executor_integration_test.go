//go:build integration

package execution

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestEngineReadsConfigurationBeforeConcurrentHTTP(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pool.Stat().AcquiredConns() != 0 {
			t.Error("HTTP phase retained a PostgreSQL connection")
		}
		if r.Header.Get("Authorization") != "Bearer current-token" {
			t.Error("HTTP did not consume the stored provider credentials")
		}
		io.WriteString(w, `{"price":123456}`)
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
 SELECT p.id,'Request ' || n,'REQUEST_' || n,$1::jsonb,5000000000
 FROM p CROSS JOIN generate_series(1,10) AS n RETURNING id
 ) INSERT INTO extractors (fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Price','PRICE_' || f.id,'json',
 '{"Price":{"Path":"$.price","OnMissing":"error"}}'::jsonb FROM f CROSS JOIN s`, request); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	inputs, err := (enginestore.Repository{DB: pool}).GetActive(ctx)
	if err != nil || len(inputs) != 10 || counter.Count.Load() != 2 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("read phase: count=%d queries=%d error=%v", len(inputs), counter.Count.Load(), err)
	}
	e, transport := executor(server.Client(), 4096)
	results, err := e.ExecuteMany(ctx, "native-read-http", inputs, 3)
	if err != nil || len(results) != 10 || counter.Count.Load() != 2 || transport.open.Load() != 0 || transport.closed.Load() != 10 {
		t.Fatalf("HTTP phase: count=%d open=%d queries=%d error=%v", len(results), transport.open.Load(), counter.Count.Load(), err)
	}
	for i, result := range results {
		if result.Err != nil || result.Run.FetcherCode != inputs[i].Code || string(result.Response.Body) != `{"price":123456}` || len(inputs[i].Extractors) != 1 {
			t.Fatalf("fetcher response/mapping association was lost: %v", result.Err)
		}
	}
	// The next storage phase can acquire the same one-connection pool immediately.
	var value int
	if err := pool.QueryRow(ctx, "SELECT 1").Scan(&value); err != nil || value != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("resources unavailable to next phase: %v", err)
	}
}
