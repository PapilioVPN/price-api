//go:build integration

package httpapi_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPPricingSettingsInvalidBodiesAndBounds(t *testing.T) {
	router, _, counter, assetID := fixture(t)
	for _, body := range []string{
		`null`, `{}`, `{} {}`, strings.Replace(globalBody, `"engine_enabled":false,`, "", 1),
		strings.Replace(globalBody, `false`, `null`, 1), strings.Replace(globalBody, `"5s"`, `5`, 1),
		strings.Replace(globalBody, `"5s"`, `"5.5s"`, 1), strings.Replace(globalBody, `:8`, `:0`, 1),
		strings.Replace(globalBody, `:8`, `:null`, 1), strings.Replace(globalBody, `:8`, `:2147483648`, 1),
		strings.TrimSuffix(globalBody, "}") + `,"unknown":true}`,
	} {
		response := request(t, router, "PUT", "/admin/pricing/settings", body, auth.Update)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid global body reached storage: %d queries=%d %s", response.Code, counter.Count.Load(), response.Body.String())
		}
	}
	for _, body := range []string{
		`null`, `{}`, strings.Replace(assetBody, `"is_active":false,`, "", 1),
		strings.Replace(assetBody, `"is_active":false`, `"is_active":null`, 1),
		strings.Replace(assetBody, `"11s"`, `null`, 1), strings.Replace(assetBody, `"third_quartile"`, `"unsupported"`, 1),
		strings.Replace(assetBody, `"priority":20`, `"priority":null`, 1),
		strings.Replace(assetBody, `,"priority":20`, ``, 1), strings.Replace(assetBody, `"priority":20`, `"priority":-1`, 1),
		strings.Replace(assetBody, `"priority":20`, `"priority":2147483648`, 1),
		strings.Replace(assetBody, `"priority":20`, `"priority":20,"unknown":true`, 1),
		strings.Replace(assetBody, `"WORLD"`, `"LOCAL/نقد"`, 1),
		`{"is_active":true,"interval":"5s","aggregation":"median","group_priorities":null}`,
		`{"is_active":true,"interval":"5s","aggregation":"median"}`,
		`{"is_active":true,"interval":"5s","aggregation":"median","group_priorities":[null]}`,
		strings.TrimSuffix(assetBody, "}") + `,"asset_id":1}`,
	} {
		response := request(t, router, "PUT", assetPath(assetID), body, auth.Update)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid asset body reached storage: %d queries=%d %s", response.Code, counter.Count.Load(), response.Body.String())
		}
	}
	groups := make([]string, 101)
	for i := range groups {
		groups[i] = fmt.Sprintf(`{"group_code":"GROUP_%d","priority":%d}`, i, i)
	}
	tooMany := `{"is_active":true,"interval":"5s","aggregation":"median","group_priorities":[` + strings.Join(groups, ",") + `]}`
	if response := request(t, router, "PUT", assetPath(assetID), tooMany, auth.Update); response.Code != 400 || counter.Count.Load() != 0 {
		t.Fatalf("configured group bound: %d queries=%d", response.Code, counter.Count.Load())
	}
	for _, path := range []string{"/admin/assets/0/pricing-settings", "/admin/assets/batch/pricing-settings",
		"/admin/assets/batch/pricing-settings?ids=bad", "/admin/assets/batch/pricing-settings?ids=0",
		"/admin/assets/batch/pricing-settings?ids=1" + strings.Repeat("&ids=1", 100)} {
		if response := request(t, router, "GET", path, "", auth.Read); response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid identity set: %s %d queries=%d", path, response.Code, counter.Count.Load())
		}
	}
	if response := request(t, router, "PUT", "/admin/pricing/settings", strings.Repeat(" ", 70000)+globalBody, auth.Update); response.Code != 413 || counter.Count.Load() != 0 {
		t.Fatalf("body bound: %d queries=%d", response.Code, counter.Count.Load())
	}
	req := httptest.NewRequest("PUT", "/admin/pricing/settings", strings.NewReader(globalBody))
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Update))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("media type: %d queries=%d", response.Code, counter.Count.Load())
	}
}

func TestHTTPPricingSettingsCancellationDeadlineAndSanitizedErrors(t *testing.T) {
	router, pool, _, assetID := fixture(t)
	for _, canceled := range []bool{true, false} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		for _, test := range []struct{ path, body string }{{"/admin/pricing/settings", globalBody}, {assetPath(assetID), assetBody}} {
			req := httptest.NewRequest("PUT", test.path, strings.NewReader(test.body)).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Update))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if !canceled && response.Code != 504 {
				t.Fatalf("expired deadline: %d %s", response.Code, response.Body.String())
			}
		}
		cancel()
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM pricing_settings) + (SELECT count(*) FROM asset_pricing_settings)").Scan(&count); err != nil || count != 0 {
		t.Fatalf("canceled mutation persisted: %d %v", count, err)
	}
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/pricing/settings", "", auth.Read)
	if response.Code != 504 {
		t.Fatalf("configured request timeout: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if _, err := pool.Exec(t.Context(), "ALTER TABLE pricing_settings RENAME COLUMN engine_enabled TO unavailable_enabled"); err != nil {
		t.Fatal(err)
	}
	response = request(t, router, "GET", "/admin/pricing/settings", "", auth.Read)
	if response.Code != 500 || !strings.Contains(response.Body.String(), "Internal server error") || strings.Contains(response.Body.String(), "column") {
		t.Fatalf("native storage error leaked: %d %s", response.Code, response.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed request retained a connection")
	}
}
