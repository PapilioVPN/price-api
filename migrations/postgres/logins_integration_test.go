//go:build integration

package postgres_test

import (
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestLoginMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Suppliers', 'SUPPLIER') RETURNING id
	) INSERT INTO providers (group_id, title, code) SELECT id, 'Test provider', 'TEST' FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 7); err != nil || len(applied) != 1 || applied[0].Source.Version != 7 {
		t.Fatalf("upgrade existing provider: %+v, %v", applied, err)
	}
	var credentials map[string]string
	if err := pool.QueryRow(ctx, "SELECT credentials FROM providers WHERE id = $1", providerID).Scan(&credentials); err != nil || credentials != nil {
		t.Fatalf("existing provider should have no credentials: %v", err)
	}
	manual := map[string]string{"username": "manual/user", "token": "test-token"}
	if _, err := pool.Exec(ctx, "UPDATE providers SET credentials = $1 WHERE id = $2", manual, providerID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM logins").Scan(&count); err != nil || count != 0 {
		t.Fatalf("manual credentials must not require or create a login: count=%d error=%v", count, err)
	}
	body := `{"username":"{{.Inputs.username}}"}`
	want := domain.Login{ProviderID: providerID,
		Inputs: map[string]string{"username": "کاربر", "password": "test-only"},
		Steps: []domain.Step{
			{Code: "login", Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/login", Timeout: 3 * time.Second,
				Headers: http.Header{"Content-Type": {"application/json"}, "X-Value": {"one", "two"}}, Body: &body},
				Success: domain.ResponseCondition{StatusCodes: []int{200}}, Capture: []domain.Capture{{Name: "token",
					Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}, Required: true}}},
			{Code: "fallback", Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/fallback", Timeout: time.Second},
				When: &domain.StepCondition{Step: "login", Match: domain.ResponseCondition{Checks: []domain.Check{{
					Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}, Operator: domain.CompareAbsentOrNull}}}},
				Success: domain.ResponseCondition{StatusCodes: []int{200}}},
		},
		Outputs:   map[string]string{"Authorization": "Bearer {{.Values.token}}"},
		AutoLogin: domain.AutoLogin{Enabled: true, OnMissingCredentials: true, Triggers: []domain.ResponseCondition{{StatusCodes: []int{419}}}},
	}
	var got domain.Login
	if err := pool.QueryRow(ctx, `INSERT INTO logins (provider_id, inputs, steps, outputs, auto_login)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING provider_id, is_active, inputs, steps, outputs, auto_login, created_at, updated_at`,
		want.ProviderID, want.Inputs, want.Steps, want.Outputs, want.AutoLogin).Scan(&got.ProviderID, &got.IsActive,
		&got.Inputs, &got.Steps, &got.Outputs, &got.AutoLogin, &got.CreatedAt, &got.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	want.IsActive, want.CreatedAt, want.UpdatedAt = true, got.CreatedAt, got.UpdatedAt
	if got.CreatedAt.IsZero() || !got.CreatedAt.Equal(got.UpdatedAt) || !reflect.DeepEqual(got, want) {
		t.Fatal("login configuration lost request order, mappings, conditions or defaults during JSONB round trip")
	}
	_, err = pool.Exec(ctx, "INSERT INTO logins (provider_id) VALUES ($1)", providerID)
	var duplicate *pgconn.PgError
	if !errors.As(err, &duplicate) || duplicate.Code != "23505" {
		t.Fatalf("multiple logins allowed for one provider: %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO logins (provider_id) VALUES (-1)")
	var missing *pgconn.PgError
	if !errors.As(err, &missing) || missing.Code != "23503" {
		t.Fatalf("orphan login allowed: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 7); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT credentials FROM providers WHERE id = $1", providerID).Scan(&credentials); err != nil || !reflect.DeepEqual(credentials, manual) {
		t.Fatalf("repeat migration changed stored credentials: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM providers WHERE id = $1", providerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM logins").Scan(&count); err != nil || count != 0 {
		t.Fatalf("provider deletion left its login: count=%d error=%v", count, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO providers (group_id, title, code)
		SELECT id, 'Preserved provider', 'PRESERVED' FROM source_groups WHERE code = 'SUPPLIER'`); err != nil {
		t.Fatal(err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 7 {
		t.Fatalf("down login migration: %+v, %v", down, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('logins')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down left logins: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'providers' AND column_name = 'credentials'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("down left the credentials column: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM providers WHERE code = 'PRESERVED'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("down changed provider records: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 7); err != nil || len(applied) != 1 {
		t.Fatalf("reapply login migration: %+v, %v", applied, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
