//go:build integration

package integration_test

import (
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
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestLoginWorkerShutdownReturnsInterruptedWorkToQueue(t *testing.T) {
	f := newRuntime(t)
	path := fmt.Sprintf("/admin/providers/%d/login", f.providerID)
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	release := make(chan struct{})
	var block atomic.Bool
	block.Store(true)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Draining the POST body lets net/http detect a client disconnect while the handler waits.
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return
		}
		if block.Load() {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				canceled <- struct{}{}
			case <-release:
			}
			return
		}
		io.WriteString(w, `{"user":{"token":"recovered"}}`)
	}))
	defer remote.Close()
	defer close(release)
	input := strings.ReplaceAll(configuration(), "https://example.invalid", remote.URL)
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, input, auth.Update), 200)
	run := data[loginruns.Response](t, request(t, f.router, "POST", path+"/runs", "", auth.Create), 202)
	i := inspector(t)
	worker := startWorker(t, f, 50*time.Millisecond)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not execute HTTP")
	}
	worker.Shutdown()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel the active HTTP request")
	}
	awaitState(t, i, run, asynq.TaskStatePending)
	previous, err := (providerpg.Repository{DB: f.pool}).GetCredentials(t.Context(), f.providerID)
	if err != nil || previous.Values != nil {
		t.Fatal("interrupted login wrote credentials")
	}
	block.Store(false)
	recovery := startWorker(t, f, time.Second)
	awaitState(t, i, run, asynq.TaskStateCompleted)
	recovery.Shutdown()
	credentials, err := (providerpg.Repository{DB: f.pool}).GetCredentials(t.Context(), f.providerID)
	if err != nil || credentials.Values["Authorization"] != "Bearer recovered" {
		t.Fatalf("recovered task did not persist credentials: %v", err)
	}
}
