//go:build integration

package bootstrap_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/PapilioVPN/price-api/internal/bootstrap"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestApplicationHealthAdminMountsAndShutdown(t *testing.T) {
	key := strings.Repeat("a", 32)
	cfg := testConfig(t, key)
	cfg.Postgres.URL = os.Getenv("TEST_PRICE_POSTGRES_URL")
	_, pool, _ := testutil.Postgres(t)
	databaseURL, err := url.Parse(cfg.Postgres.URL)
	if err != nil {
		t.Fatal(err)
	}
	query := databaseURL.Query()
	query.Set("search_path", pool.Config().ConnConfig.RuntimeParams["search_path"])
	databaseURL.RawQuery = query.Encode()
	cfg.Postgres.URL = databaseURL.String()
	cfg.Redis.URL = os.Getenv("TEST_PRICE_REDIS_URL")
	cfg.Jobs.RedisURL = os.Getenv("TEST_PRICE_JOBS_URL")
	cfg.Auth.PricingScope = "asset-pricing"
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.HTTP.Address = listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- bootstrap.Run(ctx, cfg) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("application shutdown: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("application did not shut down")
		}
	})
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	base := "http://" + cfg.HTTP.Address
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(base + "/health")
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil || response.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
				t.Fatalf("assembled health: %d %s, %v", response.StatusCode, body, readErr)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("application did not listen: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "aud": "admin", "type": "access", "jti": "assembly-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]int{"system": 1}},
	}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/health/postgres", "/admin/health/redis", "/admin/health/postgres/time", "/admin/jobs/", "/admin/jobs/api/queues"} {
		for _, authorized := range []bool{false, true} {
			request, err := http.NewRequest("GET", base+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if authorized {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
			want := http.StatusUnauthorized
			if authorized {
				want = http.StatusOK
			}
			if response.StatusCode != want {
				t.Fatalf("%s authorized=%v: %d, want %d", path, authorized, response.StatusCode, want)
			}
		}
	}
	pricingToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "aud": "admin", "type": "access", "jti": "asset-assembly-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]int{cfg.Auth.PricingScope: 1}},
	}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	// An invalid identity checks routing and the configured scope without feature persistence.
	for _, path := range []string{"/admin/fetchers/0/runs", "/admin/fetchers/batch/runs", "/admin/pricing/engine/runs", "/admin/providers/0/fetchers/runs",
		"/admin/assets/0/pricing/runs", "/admin/assets/batch/pricing/runs", "/admin/pricing/calculator/runs",
		"/admin/bubbles/codes/test/pricing/runs", "/admin/bubbles/batch/pricing/runs", "/admin/pricing/bubbles/runs"} {
		request, err := http.NewRequest("POST", base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != 401 {
			t.Fatalf("assembled engine route %s: %d", path, response.StatusCode)
		}
	}
	for _, path := range []string{"/admin/assets/not-an-id", "/admin/bubbles/not-an-id", "/admin/symbols/not-an-id",
		"/admin/source-groups/not-an-id", "/admin/providers/not-an-id",
		"/admin/fetchers/not-an-id", "/admin/providers/not-an-id/fetchers", "/admin/providers/batch/fetchers?ids=not-an-id",
		"/admin/extractors/not-an-id", "/admin/fetchers/not-an-id/extractors", "/admin/fetchers/batch/extractors?ids=not-an-id",
		"/admin/symbols/not-an-id/extractors", "/admin/symbols/batch/extractors?ids=not-an-id",
		"/admin/symbols/not-an-id/conversion", "/admin/symbols/batch/conversions?ids=not-an-id",
		"/admin/source-groups/not-an-id/providers", "/admin/source-groups/batch/providers?ids=not-an-id",
		"/admin/assets/not-an-id/symbols", "/admin/assets/batch/symbols?ids=not-an-id",
		"/admin/assets/not-an-id/pricing-settings", "/admin/assets/batch/pricing-settings?ids=not-an-id",
		"/admin/bubbles/codes/%20/pricing-settings", "/admin/bubbles/batch/pricing-settings?codes=%20",
		"/admin/assets/codes/%20/derivation", "/admin/assets/batch/derivations?codes=%20",
		"/admin/pricing/derivations/source-assets/codes/%20", "/admin/pricing/derivations/source-assets/batch?codes=%20"} {
		for _, test := range []struct {
			token  string
			status int
		}{{"", 401}, {token, 403}, {pricingToken, 400}} {
			request, err := http.NewRequest("GET", base+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.token != "" {
				request.Header.Set("Authorization", "Bearer "+test.token)
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode != test.status {
				t.Fatalf("assembled catalog route %s status=%d, want %d", path, response.StatusCode, test.status)
			}
		}
	}
}

func testConfig(t *testing.T, key string) settings.Config {
	t.Helper()
	sample, err := os.ReadFile("../../config.example.yml")
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/config.yml"
	if err := os.WriteFile(path, []byte(strings.Replace(string(sample), "key: \"\"", "key: "+key, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := settings.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
