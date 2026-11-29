//go:build integration

package pipelines_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/httpgateway"
	loginpg "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	providerservices "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	providerdomain "github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

// Observe actual native transport bodies and SQL writes without replacing either.
type observedTransport struct {
	http.RoundTripper
	open, closed atomic.Int64
}

type observedBody struct {
	io.ReadCloser
	transport *observedTransport
}

func (b observedBody) Close() error {
	err := b.ReadCloser.Close()
	b.transport.open.Add(-1)
	b.transport.closed.Add(1)
	return err
}

func (o *observedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := o.RoundTripper.RoundTrip(request)
	if err == nil {
		o.open.Add(1)
		response.Body = observedBody{ReadCloser: response.Body, transport: o}
	}
	return response, err
}

type observedCredentials struct {
	providerpg.Repository
	t         *testing.T
	pool      *pgxpool.Pool
	transport *observedTransport
	writes    atomic.Int64
}

func (o *observedCredentials) SetCredentials(ctx context.Context, id int64, values map[string]string) (*providerdomain.Credentials, error) {
	if o.transport.open.Load() != 0 || o.transport.closed.Load() == 0 || o.pool.Stat().AcquiredConns() != 0 {
		o.t.Error("persistence began before preceding phases released resources")
	}
	o.writes.Add(1)
	return o.Repository.SetCredentials(ctx, id, values)
}

func configuration(target string) domain.Configuration {
	return domain.Configuration{IsActive: true, Inputs: map[string]string{},
		Steps: []domain.Step{{Code: "login", Request: httpconfig.Request{Method: "GET", URL: target, Timeout: time.Second},
			Success: domain.ResponseCondition{StatusCodes: []int{200}}, Capture: []domain.Capture{{Name: "token", Required: true,
				Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}}}}},
		Outputs: map[string]string{"token": "{{.Values.token}}"}}
}

func provider(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(ctx, `WITH g AS (INSERT INTO source_groups (title, code) VALUES ('Test', 'TEST') RETURNING id)
		INSERT INTO providers (group_id, title, code) SELECT id, 'Test', 'TEST' FROM g RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func pipeline(t *testing.T, pool *pgxpool.Pool, client *http.Client) (pipelines.Single, *observedCredentials) {
	t.Helper()
	transport := &observedTransport{RoundTripper: client.Transport}
	ownedClient := *client
	ownedClient.Transport = transport
	credentials := &observedCredentials{Repository: providerpg.Repository{DB: pool}, t: t, pool: pool, transport: transport}
	return pipelines.Single{Configurations: services.Single{Repository: loginpg.Repository{DB: pool}},
		Login:       &execution.Executor{Gateway: httpgateway.Client{HTTP: &ownedClient, MaxResponseBytes: 4096}},
		Credentials: providerservices.Credentials{Repository: credentials}}, credentials
}

func TestSingleLoginPipelinePhaseBoundariesAndConfigurationChanges(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	id := provider(t, ctx, pool)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pool.Stat().AcquiredConns() != 0 {
			t.Error("configuration SQL connection was held during HTTP")
		}
		calls.Add(1)
		io.WriteString(w, `{"token":"ready-token"}`)
	}))
	defer server.Close()
	p, credentials := pipeline(t, pool, server.Client())
	input := configuration(server.URL)
	if _, err := p.Configurations.Save(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	for n := range 2 {
		counter.Count.Store(0)
		got, err := p.Run(ctx, id)
		if err != nil || got.Values["token"] != "ready-token" || got.ProviderID != id {
			t.Fatalf("run %d: %v", n, err)
		}
		if counter.Count.Load() != 2 || pool.Stat().AcquiredConns() != 0 || credentials.transport.open.Load() != 0 {
			t.Fatal("successful pipeline did extra SQL or retained resources")
		}
	}
	input.Outputs = map[string]string{"Authorization": "Bearer {{.Values.token}}"}
	if _, err := p.Configurations.Save(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	got, err := p.Run(ctx, id)
	if err != nil || got.Values["Authorization"] != "Bearer ready-token" || len(got.Values) != 1 {
		t.Fatalf("updated configuration was hidden by cached preparation: %v", err)
	}
	before := calls.Load()
	input.IsActive = false
	if _, err := p.Configurations.Save(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(ctx, id); !errors.Is(err, domain.ErrInactive) {
		t.Fatalf("inactive configuration: %v", err)
	}
	if _, err := p.Configurations.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("removed configuration: %v", err)
	}
	if calls.Load() != before || credentials.writes.Load() != 3 {
		t.Fatal("inactive or missing configuration executed HTTP or saved credentials")
	}
	stored, err := p.Credentials.Get(ctx, id)
	if err != nil || stored.Values["Authorization"] != "Bearer ready-token" {
		t.Fatalf("inactive/delete changed credentials: %v", err)
	}
}

func TestSingleLoginPipelineFailuresPreserveCredentials(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	id := provider(t, ctx, pool)
	var status atomic.Int64
	status.Store(200)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pool.Stat().AcquiredConns() != 0 {
			t.Error("SQL remained acquired during HTTP")
		}
		if r.URL.Path == "/wait" {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(int(status.Load()))
		switch r.URL.Path {
		case "/missing":
			io.WriteString(w, `{}`)
		case "/malformed":
			io.WriteString(w, `{"token":"secret"} trailing`)
		case "/large":
			io.WriteString(w, strings.Repeat("x", 4097))
		default:
			io.WriteString(w, `{"token":"secret"}`)
		}
	}))
	defer server.Close()
	p, observed := pipeline(t, pool, server.Client())
	store := providerpg.Repository{DB: pool}
	if _, err := store.SetCredentials(ctx, id, map[string]string{"token": "previous"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/missing", "/malformed", "/large", "/wait", "/output", "/status"} {
		t.Run(path, func(t *testing.T) {
			input := configuration(server.URL + path)
			if path == "/wait" {
				input.Steps[0].Request.Timeout = 30 * time.Millisecond
			}
			if path == "/output" {
				input.Outputs["missing"] = "{{.Values.missing}}"
			}
			if path == "/status" {
				status.Store(401)
			}
			defer status.Store(200)
			if _, err := p.Configurations.Save(ctx, id, input); err != nil {
				t.Fatal(err)
			}
			counter.Count.Store(0)
			got, err := p.Run(ctx, id)
			if err == nil || got.Values != nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("failure returned credentials or exposed content: %v", err)
			}
			if path == "/wait" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timeout cause lost: %v", err)
			}
			if path == "/large" && !errors.Is(err, domain.ErrResponseTooLarge) {
				t.Fatalf("size cause lost: %v", err)
			}
			if counter.Count.Load() != 1 || observed.writes.Load() != 0 || observed.transport.open.Load() != 0 || pool.Stat().AcquiredConns() != 0 {
				t.Fatal("failed pipeline wrote credentials or retained resources")
			}
			previous, err := store.GetCredentials(ctx, id)
			if err != nil || previous.Values["token"] != "previous" {
				t.Fatalf("old credentials changed: %v", err)
			}
		})
	}
	input := configuration(server.URL)
	if _, err := p.Configurations.Save(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Run(canceled, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE providers RENAME COLUMN updated_at TO unavailable_updated_at"); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if got, err := p.Run(ctx, id); got.Values != nil || !errors.As(err, &native) || native.Code != "42703" {
		t.Fatalf("persistence failure hidden: %v", err)
	}
	if previous, err := store.GetCredentials(ctx, id); err != nil || previous.Values["token"] != "previous" {
		t.Fatalf("failed persistence changed credentials: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 || observed.transport.open.Load() != 0 {
		t.Fatal("failed persistence leaked resources")
	}
}
