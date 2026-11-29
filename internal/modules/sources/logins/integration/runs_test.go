//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	loginconfigurations "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/configurations"
	loginruns "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/runs"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/tasks"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPLoginRunQueuesThenExecutesWithCurrentConfiguration(t *testing.T) {
	f := newRuntime(t)
	path := fmt.Sprintf("/admin/providers/%d/login", f.providerID)
	var calls atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if f.pool.Stat().AcquiredConns() != 0 {
			t.Error("SQL connection held during worker HTTP phase")
		}
		if r.URL.Path == "/login" {
			io.WriteString(w, `{"user":{"token":"new-token"}}`)
			return
		}
		t.Errorf("unexpected fallback %s", r.URL.Path)
	}))
	defer remote.Close()
	input := strings.ReplaceAll(configuration(), "https://example.invalid", remote.URL)
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, input, auth.Update), 200)
	f.counter.Count.Store(0)
	run := data[loginruns.Response](t, request(t, f.router, "POST", path+"/runs", "", auth.Create), 202)
	if run.TaskID == "" || run.Queue != f.config.Queue || f.counter.Count.Load() != 1 || calls.Load() != 0 {
		t.Fatal("submission did not only validate and enqueue")
	}
	i := inspector(t)
	info := awaitState(t, i, run, asynq.TaskStatePending)
	var payload map[string]any
	if err := json.Unmarshal(info.Payload, &payload); err != nil || len(payload) != 1 || payload["provider_id"] != float64(f.providerID) ||
		info.Type != loginqueue.TypeRun || info.Timeout != f.config.Timeout || info.Retention != f.config.Retention || info.MaxRetry != f.config.MaxRetry {
		t.Fatal("task lost policy or carried non-identity data")
	}
	// The job must observe changes made after it was accepted.
	input = strings.Replace(input, `Bearer {{.Values.token}}`, `Current {{.Values.token}}`, 1)
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, input, auth.Update), 200)
	f.counter.Count.Store(0)
	worker := startWorker(t, f, time.Second)
	info = awaitState(t, i, run, asynq.TaskStateCompleted)
	worker.Shutdown()
	var result tasks.Result
	if err := json.Unmarshal(info.Result, &result); err != nil || result.ProviderID != f.providerID || !result.CredentialsStored ||
		strings.Contains(string(info.Result), "new-token") || calls.Load() != 1 || f.counter.Count.Load() != 2 {
		t.Fatal("worker did not complete actual login/persistence or leaked credentials")
	}
	credentials, err := (providerpg.Repository{DB: f.pool}).GetCredentials(t.Context(), f.providerID)
	if err != nil || credentials.Values["Authorization"] != "Current new-token" || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("actual persisted credentials: %v", err)
	}
}

func TestHTTPLoginRunFailureIsObservableAndPreservesCredentials(t *testing.T) {
	f := newRuntime(t)
	path := fmt.Sprintf("/admin/providers/%d/login", f.providerID)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"token":"must-not-leak"}`)
	}))
	defer remote.Close()
	store := providerpg.Repository{DB: f.pool}
	if _, err := store.SetCredentials(t.Context(), f.providerID, map[string]string{"token": "previous"}); err != nil {
		t.Fatal(err)
	}
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, strings.ReplaceAll(configuration(), "https://example.invalid", remote.URL), auth.Update), 200)
	run := data[loginruns.Response](t, request(t, f.router, "POST", path+"/runs", "", auth.Create), 202)
	worker := startWorker(t, f, time.Second)
	info := awaitState(t, inspector(t), run, asynq.TaskStateArchived)
	worker.Shutdown()
	if info.LastErr == "" || info.LastFailedAt.IsZero() || strings.Contains(info.LastErr, "must-not-leak") || len(info.Result) != 0 {
		t.Fatal("failure was hidden or leaked credentials")
	}
	credentials, err := store.GetCredentials(t.Context(), f.providerID)
	if err != nil || credentials.Values["token"] != "previous" {
		t.Fatalf("failed login changed credentials: %v", err)
	}
}
