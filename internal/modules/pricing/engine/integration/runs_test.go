//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/tasks"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestEngineRunSingleQueuesIdentityAndExecutesCurrentConfiguration(t *testing.T) {
	f := newRuntime(t, 1, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer changed-token" {
			t.Error("worker did not load current credentials")
		}
		good(w, r)
	})
	run := accepted(t, request(t, f, fmt.Sprintf("/admin/fetchers/%d/runs", f.ids[0]), "", auth.Create))
	if f.calls.Load() != 0 || f.queries.Count.Load() != 0 {
		t.Fatal("acceptance executed source work or read its configuration")
	}
	info := await(t, f, run, asynq.TaskStatePending)
	var payload map[string]int64
	if err := json.Unmarshal(info.Payload, &payload); err != nil || len(payload) != 1 || payload["fetcher_id"] != f.ids[0] || info.Type != enginequeue.TypeSingle ||
		info.Timeout != f.config.Timeout || info.Retention != f.config.Retention || info.MaxRetry != 0 {
		t.Fatal("queued task lost policy or contained non-identity data")
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE providers SET credentials='{"token":"changed-token"}'::jsonb WHERE id=$1`, f.providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE extractors SET fields='{"Price":{"Path":"$.changed","OnMissing":"error"}}'::jsonb,updated_at=clock_timestamp()`); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	worker := startWorker(t, f, time.Second)
	info = await(t, f, run, asynq.TaskStateCompleted)
	worker.Shutdown()
	var result tasks.Result
	if err := json.Unmarshal(info.Result, &result); err != nil || result.Fetchers != 1 || result.FetcherErrors != 0 || result.Extractors != 1 || f.calls.Load() != 1 || f.queries.Count.Load() != 2 || f.cacheCounter.Pipelines.Load() != 2 {
		t.Fatalf("native worker did not persist current quote: result=%+v error=%v", result, err)
	}
	if strings.Contains(string(info.Result), "changed-token") || strings.Contains(string(info.Result), "456") {
		t.Fatal("task result leaked source data")
	}
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || len(quotes) != 1 || *quotes[0].Fields.Price.Value != 456 || quotes[0].RunID != run.TaskID {
		t.Fatal("worker completion did not match actual cache write")
	}
}

func TestEngineRunCollectionsExecuteNativeScopesWithConstantQueries(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f := newRuntime(t, size, good)
			data, _ := json.Marshal(struct {
				IDs []int64 `json:"ids"`
			}{IDs: append(f.ids, f.ids[0])})
			// The bound applies to the requested set before deduplication.
			if size == 100 {
				data, _ = json.Marshal(struct {
					IDs []int64 `json:"ids"`
				}{IDs: f.ids})
			}
			run := accepted(t, request(t, f, "/admin/fetchers/batch/runs", string(data), auth.Create))
			info := await(t, f, run, asynq.TaskStatePending)
			var payload enginequeue.CollectionPayload
			if err := json.Unmarshal(info.Payload, &payload); err != nil || len(payload.FetcherIDs) != size || info.Type != enginequeue.TypeCollection || f.queries.Count.Load() != 0 {
				t.Fatal("batch submission repeated single reads or lost its identity set")
			}
			worker := startWorker(t, f, time.Second)
			info = await(t, f, run, asynq.TaskStateCompleted)
			worker.Shutdown()
			var result tasks.Result
			if err := json.Unmarshal(info.Result, &result); err != nil || result.Fetchers != size || result.Extractors != size || f.queries.Count.Load() != 3 || f.cacheCounter.Pipelines.Load() != 2 || f.calls.Load() != int64(size) {
				t.Fatalf("batch worker: result=%+v queries=%d error=%v", result, f.queries.Count.Load(), err)
			}
		})
	}
}

func TestEngineRunAllAndProviderUseCurrentSettingsWithoutEnablingScheduler(t *testing.T) {
	f := newRuntime(t, 3, good)
	if _, err := f.pool.Exec(f.ctx, `WITH p AS (
 INSERT INTO providers(group_id,title,code,credentials) SELECT group_id,'Other',$2 || 'Q',credentials FROM providers WHERE id=$1 RETURNING id)
 UPDATE fetchers SET provider_id=p.id FROM p WHERE fetchers.id=$3`, f.providerID, f.prefix, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	provider := accepted(t, request(t, f, fmt.Sprintf("/admin/providers/%d/fetchers/runs", f.providerID), "", auth.Create))
	all := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	if f.calls.Load() != 0 || f.queries.Count.Load() != 0 {
		t.Fatal("scope submission performed source work")
	}
	worker := startWorker(t, f, time.Second)
	pinfo := await(t, f, provider, asynq.TaskStateCompleted)
	ainfo := await(t, f, all, asynq.TaskStateCompleted)
	worker.Shutdown()
	var p, a tasks.Result
	if json.Unmarshal(pinfo.Result, &p) != nil || json.Unmarshal(ainfo.Result, &a) != nil || p.Fetchers != 2 || a.Fetchers != 3 || f.calls.Load() != 5 || f.queries.Count.Load() != 6 {
		t.Fatal("provider/all scopes or current settings query count lost")
	}
}

func TestEngineRunSourceFailuresCompleteWithObservableCounts(t *testing.T) {
	f := newRuntime(t, 3, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("index") {
		case "0":
			w.WriteHeader(401)
			io.WriteString(w, `{"secret":"must-not-leak"}`)
		case "1":
			io.WriteString(w, `{"price":"bad"}`)
		default:
			good(w, r)
		}
	})
	run := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	worker := startWorker(t, f, time.Second)
	info := await(t, f, run, asynq.TaskStateCompleted)
	worker.Shutdown()
	var result tasks.Result
	if err := json.Unmarshal(info.Result, &result); err != nil || result.Fetchers != 3 || result.FetcherErrors != 1 || result.ExtractorErrors != 1 || result.SkippedExtractors != 1 || strings.Contains(string(info.Result), "must-not-leak") {
		t.Fatal("source errors were hidden, retried as job failures, or leaked")
	}
	state, err := f.store.GetFetcherState(f.ctx, f.code(0))
	if err != nil || state.Statistics.Errors != 1 || *state.Latest.HTTPStatusCode != 401 {
		t.Fatal("completed job did not store fetcher error")
	}
}

func TestEngineRunTerminalFailuresAreArchivedWithoutSourceData(t *testing.T) {
	f := newRuntime(t, 1, good)
	if _, err := f.pool.Exec(f.ctx, `DELETE FROM pricing_settings`); err != nil {
		t.Fatal(err)
	}
	missing := accepted(t, request(t, f, "/admin/fetchers/999999/runs", "", auth.Create))
	unconfigured := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	malformed, err := f.queue.Enqueue(asynq.NewTask(enginequeue.TypeSingle, []byte(`{"fetcher_id":1,"secret":"must-not-leak"}`)), asynq.Queue(f.config.Queue), asynq.MaxRetry(3), asynq.Retention(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	worker := startWorker(t, f, time.Second)
	for _, run := range []engineruns.Response{missing, unconfigured, {TaskID: malformed.ID, Queue: malformed.Queue}} {
		info := await(t, f, run, asynq.TaskStateArchived)
		if info.LastErr == "" || strings.Contains(info.LastErr, "must-not-leak") || info.Retried != 0 || len(info.Result) != 0 {
			t.Fatal("terminal failure retried, leaked input or reported completion")
		}
	}
	worker.Shutdown()
	if f.calls.Load() != 0 {
		t.Fatal("terminal configuration/payload failure contacted source")
	}
}

func TestEngineRunCacheFailureIsArchivedWithoutClaimingCompletion(t *testing.T) {
	f := newRuntime(t, 1, good)
	if err := f.store.Client.Set(f.ctx, "pricing:engine:quotes:"+f.symbol, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	run := accepted(t, request(t, f, fmt.Sprintf("/admin/fetchers/%d/runs", f.ids[0]), "", auth.Create))
	worker := startWorker(t, f, time.Second)
	info := await(t, f, run, asynq.TaskStateArchived)
	worker.Shutdown()
	if info.LastErr != "engine execution failed" || len(info.Result) != 0 || f.calls.Load() != 1 {
		t.Fatal("cache failure was hidden, leaked native details or replayed HTTP")
	}
}

func TestEngineRoutesCoexistWithSourceManagement(t *testing.T) {
	f := newRuntime(t, 1, good)
	// Existing source management routes must coexist with engine run routes.
	get := httptest.NewRequest("GET", "/admin/fetchers/active", nil)
	get.Header.Set("Authorization", "Bearer "+token(t, "engine-pricing", auth.Read))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, get)
	if w.Code != 200 {
		t.Fatalf("source route shadowed by engine: %d %s", w.Code, w.Body.String())
	}
}
