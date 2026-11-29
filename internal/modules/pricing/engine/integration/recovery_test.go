//go:build integration

package integration_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	enginetasks "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/tasks"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
	loginpg "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	logintasks "github.com/PapilioVPN/price-api/internal/modules/sources/logins/tasks"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func saveRecovery(t *testing.T, f *runtime, enabled, active bool, status int) {
	t.Helper()
	_, err := (loginpg.Repository{DB: f.pool}).Save(f.ctx, logindomain.Login{ProviderID: f.providerID, IsActive: active,
		AutoLogin: logindomain.AutoLogin{Enabled: enabled, Triggers: []logindomain.ResponseCondition{{StatusCodes: []int{status}}}},
		Steps: []logindomain.Step{{Code: "authenticate", Request: httpconfig.Request{Method: "GET", URL: f.remoteURL + "/login", Timeout: time.Second},
			Success: logindomain.ResponseCondition{StatusCodes: []int{200}}, Capture: []logindomain.Capture{{Name: "token", Required: true,
				Selector: logindomain.Selector{Source: logindomain.ValueJSONPath, Path: "$.token"}}}}}, Outputs: map[string]string{"token": "{{.Values.token}}"}})
	if err != nil {
		t.Fatal(err)
	}
}

func completedType(t *testing.T, f *runtime, taskType string) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		list, err := f.inspector.ListCompletedTasks(f.config.Queue, asynq.PageSize(1000))
		if err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Fatal(err)
		}
		for _, task := range list {
			if task.Type == taskType {
				return task
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no completed task of type %s", taskType)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEngineRecoveryNativeChainAndConstantQueries(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var logins atomic.Int64
			var f *runtime
			f = newRuntime(t, size, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/login" {
					logins.Add(1)
					state, err := f.store.GetFetcherState(f.ctx, f.code(0))
					if err != nil || state.Latest.HTTPStatusCode == nil || *state.Latest.HTTPStatusCode != 401 {
						t.Error("login began before source failure was cached")
					}
					io.WriteString(w, `{"token":"fresh-secret"}`)
					return
				}
				if r.Header.Get("Authorization") != "Bearer fresh-secret" {
					w.WriteHeader(401)
					return
				}
				good(w, r)
			})
			saveRecovery(t, f, true, true, 401)
			f.queries.Count.Store(0)
			path, wantQueries := "/admin/pricing/engine/runs", int64(8)
			if size == 1 {
				path = fmt.Sprintf("/admin/fetchers/%d/runs", f.ids[0])
				wantQueries = 7
			}
			run := accepted(t, request(t, f, path, "", auth.Create))
			worker := startWorker(t, f, time.Second)
			initial := await(t, f, run, asynq.TaskStateCompleted)
			var summary enginetasks.Result
			if json.Unmarshal(initial.Result, &summary) != nil || summary.LoginRequests != 1 || summary.FetcherErrors != size {
				t.Fatal("provider login was not deduplicated")
			}
			login := completedType(t, f, loginqueue.TypeAutomatic)
			var loginResult logintasks.Result
			if json.Unmarshal(login.Result, &loginResult) != nil || !loginResult.CredentialsStored || loginResult.FollowupTaskID == "" {
				t.Fatal("login did not publish persisted success")
			}
			event := await(t, f, engineruns.Response{TaskID: loginResult.FollowupTaskID, Queue: f.config.Queue}, asynq.TaskStateCompleted)
			var next struct {
				TaskID string `json:"refetch_task_id"`
				Queue  string `json:"queue"`
			}
			if json.Unmarshal(event.Result, &next) != nil || event.Type != loginqueue.TypeSucceeded || next.TaskID == "" {
				t.Fatal("login success did not enqueue refetch")
			}
			refetch := await(t, f, engineruns.Response{TaskID: next.TaskID, Queue: next.Queue}, asynq.TaskStateCompleted)
			worker.Shutdown()
			if refetch.Type != enginequeue.TypeRefetch || logins.Load() != 1 || f.calls.Load() != int64(2*size+1) || f.queries.Count.Load() != wantQueries || f.cacheCounter.Pipelines.Load() != 5 {
				t.Fatalf("chain: logins=%d HTTP=%d SQL=%d cache=%d", logins.Load(), f.calls.Load(), f.queries.Count.Load(), f.cacheCounter.Pipelines.Load())
			}
			quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
			if err != nil || len(quotes) != size {
				t.Fatal("refetch did not save provider quotes", err)
			}
			for _, quote := range quotes {
				if quote.RunID != refetch.ID || quote.Fields.Price.Value == nil || *quote.Fields.Price.Value != 123 {
					t.Fatal("refetch did not consume committed credentials")
				}
			}
			for _, info := range []*asynq.TaskInfo{initial, login, event, refetch} {
				if strings.Contains(string(info.Payload)+string(info.Result)+info.LastErr, "fresh-secret") {
					t.Fatal("queue leaked credentials")
				}
			}
		})
	}
}

func TestEngineRecoveryRuleGates(t *testing.T) {
	for _, scenario := range []string{"missing", "inactive", "disabled", "unmatched"} {
		t.Run(scenario, func(t *testing.T) {
			f := newRuntime(t, 1, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) })
			if scenario != "missing" {
				status := 401
				if scenario == "unmatched" {
					status = 403
				}
				saveRecovery(t, f, scenario != "disabled", scenario != "inactive", status)
			}
			f.queries.Count.Store(0)
			run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
			worker := startWorker(t, f, time.Second)
			info := await(t, f, run, asynq.TaskStateCompleted)
			worker.Shutdown()
			var summary enginetasks.Result
			queue, err := f.inspector.GetQueueInfo(f.config.Queue)
			if err != nil || json.Unmarshal(info.Result, &summary) != nil || summary.LoginRequests != 0 || queue.Pending != 0 || queue.Archived != 0 || queue.Completed != 1 || f.calls.Load() != 1 || f.queries.Count.Load() != 3 {
				t.Fatal("rule gate triggered unexpected work or SQL", err)
			}
		})
	}
}

func TestEngineRecoveryFailedLoginPreservesCredentials(t *testing.T) {
	f := newRuntime(t, 1, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"token":"must-not-leak"}`)
	})
	saveRecovery(t, f, true, true, 401)
	run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	worker := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateCompleted)
	deadline := time.Now().Add(3 * time.Second)
	for {
		list, err := f.inspector.ListArchivedTasks(f.config.Queue)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 1 {
			if list[0].Type != loginqueue.TypeAutomatic || strings.Contains(list[0].LastErr, "must-not-leak") {
				t.Fatal("unsafe login failure")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("login failure not archived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	worker.Shutdown()
	credentials, err := (providerpg.Repository{DB: f.pool}).GetCredentials(f.ctx, f.providerID)
	queue, _ := f.inspector.GetQueueInfo(f.config.Queue)
	if err != nil || credentials.Values["token"] != "ready" || f.calls.Load() != 2 || queue.Completed != 1 || queue.Pending != 0 {
		t.Fatal("failed login changed credentials or refetched", err)
	}
}

func TestEngineRecoveryRefetchDoesNotLoop(t *testing.T) {
	var logins atomic.Int64
	f := newRuntime(t, 1, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			logins.Add(1)
			io.WriteString(w, `{"token":"still-invalid"}`)
			return
		}
		w.WriteHeader(401)
	})
	saveRecovery(t, f, true, true, 401)
	run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	worker := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateCompleted)
	info := completedType(t, f, enginequeue.TypeRefetch)
	worker.Shutdown()
	var summary enginetasks.Result
	queue, err := f.inspector.GetQueueInfo(f.config.Queue)
	if err != nil || json.Unmarshal(info.Result, &summary) != nil || summary.FetcherErrors != 1 || summary.LoginRequests != 0 || logins.Load() != 1 || f.calls.Load() != 3 || queue.Pending != 0 || queue.Completed != 4 {
		t.Fatal("refetch recursively requested login", err)
	}
}

func TestEngineRecoveryQueuedAutomaticRechecksOptIn(t *testing.T) {
	f := newRuntime(t, 1, good)
	saveRecovery(t, f, true, true, 401)
	producer := loginqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: time.Second, Retention: time.Hour}
	run, err := producer.EnqueueAutomatic(f.ctx, f.providerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE logins SET auto_login='{"Enabled":false}'::jsonb WHERE provider_id=$1`, f.providerID); err != nil {
		t.Fatal(err)
	}
	worker := startWorker(t, f, time.Second)
	info := await(t, f, engineruns.Response{TaskID: run.ID, Queue: run.Queue}, asynq.TaskStateArchived)
	worker.Shutdown()
	if f.calls.Load() != 0 || info.LastErr != "automatic login is disabled" {
		t.Fatal("queued login ignored current opt-in")
	}
}

func TestEngineRecoveryManualLoginRefetchesOnlyItsProvider(t *testing.T) {
	f := newRuntime(t, 2, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			io.WriteString(w, `{"token":"manual-fresh"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer manual-fresh" {
			t.Error("refetch ran before credential persistence")
		}
		good(w, r)
	})
	if _, err := f.pool.Exec(f.ctx, `WITH p AS (
 INSERT INTO providers(group_id,title,code) SELECT group_id,'Other',$2 FROM providers WHERE id=$1 RETURNING id)
 UPDATE fetchers SET provider_id=p.id FROM p WHERE fetchers.id=$3`, f.providerID, f.prefix+"OTHER", f.ids[1]); err != nil {
		t.Fatal(err)
	}
	saveRecovery(t, f, false, true, 401)
	run := accepted(t, request(t, f, fmt.Sprintf("/admin/providers/%d/login/runs", f.providerID), "", auth.Create))
	worker := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateCompleted)
	completedType(t, f, enginequeue.TypeRefetch)
	worker.Shutdown()
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || f.calls.Load() != 2 || len(quotes) != 1 || quotes[0].ProviderCode != f.prefix+"P" {
		t.Fatal("manual login skipped refetch or read another provider", err)
	}
}

func TestEngineRecoveryMissingCredentials(t *testing.T) {
	f := newRuntime(t, 1, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			io.WriteString(w, `{"token":"fresh"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh" {
			t.Error("unexpected source request without credentials")
		}
		good(w, r)
	})
	saveRecovery(t, f, true, true, 401)
	if _, err := f.pool.Exec(f.ctx, `UPDATE providers SET credentials=NULL WHERE id=$1`, f.providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE logins SET auto_login=jsonb_set(auto_login,'{OnMissingCredentials}','true'::jsonb) WHERE provider_id=$1`, f.providerID); err != nil {
		t.Fatal(err)
	}
	run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	worker := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateCompleted)
	completedType(t, f, enginequeue.TypeRefetch)
	worker.Shutdown()
	if f.calls.Load() != 2 {
		t.Fatal("missing credentials performed source HTTP before recovery or failed to refetch")
	}
}

func TestEngineRecoveryCacheFailureDoesNotPublishLogin(t *testing.T) {
	f := newRuntime(t, 1, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) })
	saveRecovery(t, f, true, true, 401)
	if err := f.store.Client.Set(f.ctx, "pricing:engine:quotes:"+f.symbol, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	worker := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateArchived)
	worker.Shutdown()
	queue, err := f.inspector.GetQueueInfo(f.config.Queue)
	if err != nil || f.calls.Load() != 1 || queue.Archived != 1 || queue.Pending != 0 || queue.Completed != 0 {
		t.Fatal("recovery published after failed cache storage", err)
	}
}

func TestEngineRecoveryPublicationFailureKeepsCommittedCredentials(t *testing.T) {
	f := newRuntime(t, 1, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"token":"committed"}`) })
	saveRecovery(t, f, true, true, 401)
	producer := loginqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: time.Second, Retention: time.Hour}
	run, err := producer.EnqueueAutomatic(f.ctx, f.providerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.queue.Close(); err != nil {
		t.Fatal(err)
	}
	worker := startWorker(t, f, time.Second)
	info := await(t, f, engineruns.Response{TaskID: run.ID, Queue: run.Queue}, asynq.TaskStateArchived)
	worker.Shutdown()
	credentials, err := (providerpg.Repository{DB: f.pool}).GetCredentials(f.ctx, f.providerID)
	if err != nil || credentials.Values["token"] != "committed" || f.calls.Load() != 1 || info.LastErr != "credentials stored; login success event could not be queued" {
		t.Fatal("publication failure hid committed credentials or replayed login", err)
	}
}
