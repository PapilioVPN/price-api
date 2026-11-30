//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/services"
	enginepg "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	providerservices "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

func configurationWrite(t *testing.T, f *runtime, method, path, body string, status int) int64 {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token(t, "engine-pricing", auth.Create|auth.Update|auth.Delete))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if status < 300 && json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatal("invalid response")
	}
	return response.Data.ID
}

func warmConfiguration(t *testing.T, f *runtime) {
	t.Helper()
	q := services.Collection{Repository: enginepg.Repository{DB: f.pool}, Cache: f.configurations}
	if _, err := q.GetActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetByProviderID(t.Context(), f.providerID); err != nil {
		t.Fatal(err)
	}
	if size, err := f.store.Client.HLen(t.Context(), f.configurations.Key).Result(); err != nil || size < 2 {
		t.Fatal("configuration cache not warmed", err)
	}
}

// Observe the real Redis invalidation boundary: no borrowed SQL resource may
// cross from a committed configuration write into its cache phase.
type invalidationHook struct {
	key   string
	check func()
}

func (h invalidationHook) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (h invalidationHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (h invalidationHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, commands []redis.Cmder) error {
		for _, command := range commands {
			if command.Name() == "del" && len(command.Args()) > 1 && command.Args()[1] == h.key {
				h.check()
			}
		}
		return next(ctx, commands)
	}
}

func TestEngineConfigurationManagementWritesForgetAllViews(t *testing.T) {
	f := newRuntime(t, 1, good)
	f.ctx = t.Context()
	var assetID, symbolID, groupID int64
	if err := f.pool.QueryRow(f.ctx, `SELECT s.asset_id,s.id,p.group_id FROM symbols s CROSS JOIN providers p WHERE s.code=$1 AND p.id=$2`, f.symbol, f.providerID).Scan(&assetID, &symbolID, &groupID); err != nil {
		t.Fatal(err)
	}
	invalidations := 0
	f.store.Client.AddHook(invalidationHook{key: f.configurations.Key, check: func() {
		invalidations++
		if f.pool.Stat().AcquiredConns() != 0 {
			t.Error("SQL connection retained during forget")
		}
	}})
	for _, item := range []struct{ path, body string }{
		{"/admin/assets", `{"title":"New asset","code":"NEW"}`},
		{"/admin/symbols", fmt.Sprintf(`{"asset_id":%d,"title":"New symbol","code":"NEW","currency":"rial"}`, assetID)},
		{"/admin/source-groups", `{"title":"New group","code":"NEW"}`},
		{"/admin/providers", fmt.Sprintf(`{"group_id":%d,"title":"New provider","code":"NEW"}`, groupID)},
		{"/admin/fetchers", fmt.Sprintf(`{"provider_id":%d,"title":"New fetcher","code":"NEW","request":{"method":"GET","url":"https://example.invalid","timeout":"1s"},"poll_interval":"5s"}`, f.providerID)},
		{"/admin/extractors", fmt.Sprintf(`{"fetcher_id":%d,"symbol_id":%d,"title":"New mapping","code":"NEW","format":"json","fields":{"price":{"path":"$.value","on_missing":"error"}}}`, f.ids[0], symbolID)},
	} {
		t.Run(item.path, func(t *testing.T) {
			warmConfiguration(t, f)
			id := configurationWrite(t, f, "POST", item.path, item.body, 201)
			if id == 0 {
				t.Fatal("missing created identity")
			}
			if f.store.Client.Exists(f.ctx, f.configurations.Key).Val() != 0 {
				t.Fatal("create did not forget cached membership")
			}
			for _, method := range []string{"PATCH", "DELETE"} {
				warmConfiguration(t, f)
				configurationWrite(t, f, method, fmt.Sprintf("%s/%d", item.path, id), `{"title":"Changed"}`, 200)
				if f.store.Client.Exists(f.ctx, f.configurations.Key).Val() != 0 {
					t.Fatal("mutation did not forget projections")
				}
			}
		})
	}
	loginPath := fmt.Sprintf("/admin/providers/%d/login", f.providerID)
	loginBody := `{"is_active":true,"steps":[{"code":"login","request":{"method":"GET","url":"https://example.invalid/login","timeout":"1s"},"success":{"status_codes":[200]},"capture":[{"name":"token","required":true,"selector":{"source":"json_path","path":"$.token"}}]}],"outputs":{"token":"{{.Values.token}}"},"auto_login":{"enabled":true,"triggers":[{"status_codes":[401]}]}}`
	for _, item := range []struct{ method, path, body string }{
		{"PUT", loginPath, loginBody}, {"DELETE", loginPath, ""},
		{"PUT", fmt.Sprintf("/admin/providers/%d/credentials", f.providerID), `{"values":{"token":"fresh"}}`},
		{"DELETE", fmt.Sprintf("/admin/providers/%d/credentials", f.providerID), ""},
	} {
		warmConfiguration(t, f)
		configurationWrite(t, f, item.method, item.path, item.body, 200)
		if f.store.Client.Exists(f.ctx, f.configurations.Key).Val() != 0 {
			t.Fatal("login/credential mutation did not forget execution inputs")
		}
	}
	if invalidations != 22 {
		t.Fatalf("invalidations=%d want22", invalidations)
	}
	warmConfiguration(t, f)
	before := invalidations
	configurationWrite(t, f, "PATCH", fmt.Sprintf("/admin/fetchers/%d", f.ids[0]), `{}`, 400)
	configurationWrite(t, f, "DELETE", "/admin/fetchers/999999", "", 404)
	configurationWrite(t, f, "DELETE", fmt.Sprintf("/admin/source-groups/%d", groupID), "", 409)
	if invalidations != before || f.store.Client.Exists(f.ctx, f.configurations.Key).Val() != 1 {
		t.Fatal("rejected writes invalidated committed cache")
	}
	if f.calls.Load() != 0 {
		t.Fatal("configuration management performed provider HTTP")
	}
}

func TestEngineConfigurationReloadsCredentialMappingAndCascadeChanges(t *testing.T) {
	f := newRuntime(t, 1, good)
	f.ctx = t.Context()
	q := services.Single{Repository: enginepg.Repository{DB: f.pool}, Cache: f.configurations}
	first, err := q.GetByFetcherID(f.ctx, f.ids[0])
	if err != nil || first == nil {
		t.Fatal(err)
	}
	configurationWrite(t, f, "PUT", fmt.Sprintf("/admin/providers/%d/credentials", f.providerID), `{"values":{"token":"replacement"}}`, 200)
	current, err := q.GetByFetcherID(f.ctx, f.ids[0])
	if err != nil || current.Credentials["token"] != "replacement" {
		t.Fatal("stale credentials after committed change", err)
	}
	configurationWrite(t, f, "PATCH", fmt.Sprintf("/admin/extractors/%d", current.Extractors[0].ID), `{"format":"json","fields":{"price":{"path":"$.changed","on_missing":"market_closed"}}}`, 200)
	current, err = q.GetByFetcherID(f.ctx, f.ids[0])
	if err != nil || current.Extractors[0].Fields.Price.Path != "$.changed" {
		t.Fatal("stale extraction configuration", err)
	}
	var assetID int64
	if err := f.pool.QueryRow(f.ctx, "SELECT asset_id FROM symbols WHERE code=$1", f.symbol).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	configurationWrite(t, f, "DELETE", fmt.Sprintf("/admin/assets/%d", assetID), "", 200)
	current, err = q.GetByFetcherID(f.ctx, f.ids[0])
	if err != nil || current == nil || len(current.Extractors) != 0 {
		t.Fatal("cascaded symbol/mapping remained cached", err)
	}
}

type failedForgetter struct {
	cause     error
	poolCheck func()
}

func (f failedForgetter) Forget(context.Context) error { f.poolCheck(); return f.cause }

func TestEngineConfigurationInvalidationFailurePreservesCommittedCredentials(t *testing.T) {
	f := newRuntime(t, 1, good)
	f.ctx = t.Context()
	warmConfiguration(t, f)
	cause := errors.New("controlled cache failure")
	service := providerservices.Credentials{Repository: providerpg.Repository{DB: f.pool}, Configurations: failedForgetter{cause: cause, poolCheck: func() {
		if f.pool.Stat().AcquiredConns() != 0 {
			t.Fatal("credentials not committed/released before forget")
		}
	}}}
	value, err := service.Set(f.ctx, f.providerID, map[string]string{"token": "committed"})
	var failure *cache.InvalidationError
	if !errors.As(err, &failure) || !errors.Is(err, cause) || value.Values["token"] != "committed" {
		t.Fatal("partial effect or cause lost", err)
	}
	persisted, err := (providerpg.Repository{DB: f.pool}).GetCredentials(f.ctx, f.providerID)
	if err != nil || persisted.Values["token"] != "committed" {
		t.Fatal("cache failure undid/hid committed credentials", err)
	}
	if err := f.configurations.Forget(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestEngineConfigurationCallerTransactionInvalidatesAfterOuterCommit(t *testing.T) {
	f := newRuntime(t, 1, good)
	f.ctx = t.Context()
	q := services.Single{Repository: enginepg.Repository{DB: f.pool}, Cache: f.configurations}
	if _, err := q.GetByFetcherID(f.ctx, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	for _, commit := range []bool{false, true} {
		tx, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		service := providerservices.Credentials{Repository: providerpg.Repository{DB: tx}}
		if _, err := service.Set(f.ctx, f.providerID, map[string]string{"token": "transaction"}); err != nil {
			t.Fatal(err)
		}
		if commit {
			err = tx.Commit(f.ctx)
		} else {
			err = tx.Rollback(f.ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		before, err := q.GetByFetcherID(f.ctx, f.ids[0])
		if err != nil || before.Credentials["token"] != "ready" {
			t.Fatal("transaction-scoped service invalidated before caller commit", err)
		}
		if commit {
			if err := f.configurations.Forget(f.ctx); err != nil {
				t.Fatal(err)
			}
			after, err := q.GetByFetcherID(f.ctx, f.ids[0])
			if err != nil || after.Credentials["token"] != "transaction" {
				t.Fatal("outer-commit invalidation did not reload", err)
			}
		}
	}
}
