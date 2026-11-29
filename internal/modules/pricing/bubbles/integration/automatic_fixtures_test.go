//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	calculatorstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	calculatortasks "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
)

type automaticRuntime struct {
	*runRuntime
	calculatorConfig settings.CalculatorConfig
	calculatorQueue  calculatorqueue.Client
	ids              []int64
}

func newAutomaticRuntime(t *testing.T, count int) *automaticRuntime {
	t.Helper()
	// Whole-cache failure tests own this native logical DB within the invocation.
	uri, err := url.Parse(os.Getenv("TEST_PRICE_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	uri.Path = "/5"
	t.Setenv("TEST_PRICE_REDIS_URL", uri.String())
	jobs, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobs.Close() })
	cfg := settings.CalculatorConfig{Queue: "calculator-events-" + uuid.NewString(), Timeout: 7 * time.Second, Retention: 2 * time.Hour, ConfigurationCacheTTL: 30 * time.Second}
	prefix := uuid.NewString()
	f := newRunRuntime(t, count, calculator.Module, derivations.Module,
		fx.Supply(cfg, fx.Annotate(jobs, fx.ResultTags(`name:"jobs"`))),
		fx.Decorate(func(store *calculatorstore.ConfigurationCache) *calculatorstore.ConfigurationCache {
			store.Key = prefix + ":calculator-configuration"
			t.Cleanup(func() { _ = store.Client.Del(context.Background(), store.Key).Err() })
			return store
		}))
	result := &automaticRuntime{runRuntime: f, calculatorConfig: cfg, calculatorQueue: calculatorqueue.Client{Queue: f.queue, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}}
	t.Cleanup(func() {
		queues, err := f.inspector.Queues()
		if err != nil {
			t.Error(err)
			return
		}
		for _, name := range queues {
			if name == cfg.Queue {
				if err := f.inspector.DeleteQueue(name, true); err != nil {
					t.Error(err)
				}
			}
		}
	})
	group := strings.TrimSuffix(f.rateCode, "-rate") + "-g"
	// Controlled cached sources: domestic observations are newer than the global
	// symbol of the same provider. Calculator chooses domestic; bubble settings
	// explicitly select the global symbol and use the cached dollar conversion.
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO asset_pricing_settings(asset_id,is_active,interval_ns,aggregation,group_priorities)
    SELECT id,true,3600000000000,'mean',jsonb_build_array(jsonb_build_object('GroupCode',$2::text,'Priority',0)) FROM assets WHERE code=ANY($1::text[])`, []any{f.codes, group}},
		{`INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Domestic',code||'-d','rial' FROM assets WHERE code=ANY($1::text[])`, []any{f.codes}},
		{`INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
         SELECT id,'rial','1','1','',1 FROM symbols WHERE code=ANY($1::text[])`, []any{domesticCodes(f.codes)}},
		{`INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields) SELECT f.id,s.id,'Domestic',s.code,'json','{}'
    FROM fetchers f CROSS JOIN symbols s WHERE s.code=ANY($1::text[])`, []any{domesticCodes(f.codes)}},
	} {
		if _, err := f.pool.Exec(f.ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := f.pool.Query(f.ctx, "SELECT id FROM assets WHERE code=ANY($1::text[]) ORDER BY code", f.codes)
	if err != nil {
		t.Fatal(err)
	}
	result.ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	observations, err := f.sources.GetQuotesBySymbolCode(f.ctx, f.codes[0]+"-s")
	if err != nil {
		t.Fatal(err)
	}
	q := observations[0]
	input := enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "domestic-source", FetcherCode: q.FetcherCode, ProviderCode: q.ProviderCode, Status: enginedomain.FetcherSuccess}}
	for _, code := range f.codes {
		amount := int64(200000)
		domestic := enginedomain.Quote{RunID: "domestic-source", ProviderCode: q.ProviderCode, GroupCode: q.GroupCode, FetcherCode: q.FetcherCode, ExtractorCode: code + "-d", SymbolCode: code + "-d", Currency: "rial", Status: enginedomain.ExtractorSuccess, ObservedAt: time.Unix(3, 0).UTC(), Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Value: &amount, Status: enginedomain.FieldAvailable}}}
		input.Extractors = append(input.Extractors, enginedomain.ExtractorObservation{Quote: domestic, Run: enginedomain.ExtractorRun{RunID: domestic.RunID, FetcherCode: q.FetcherCode, ExtractorCode: domestic.ExtractorCode, SymbolCode: domestic.SymbolCode, Status: enginedomain.ExtractorSuccess}})
	}
	if err := f.sources.Save(f.ctx, input); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, code := range f.codes {
			if err := f.store.Client.Del(context.Background(), "pricing:engine:quotes:"+code+"-d", "pricing:engine:extractors:"+code+"-d").Err(); err != nil {
				t.Error(err)
			}
		}
	})
	f.queries.Count.Store(0)
	f.cache.Reset()
	return result
}

func domesticCodes(codes []string) []string {
	result := make([]string, len(codes))
	for i, code := range codes {
		result[i] = code + "-d"
	}
	return result
}

func startAutomaticWorker(t *testing.T, f *automaticRuntime, queue string, mux *asynq.ServeMux) *asynq.Server {
	t.Helper()
	worker := asynq.NewServer(f.options, asynq.Config{Concurrency: 1, Queues: map[string]int{queue: 1}, TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: time.Second})
	if err := worker.Start(mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	return worker
}

func awaitAutomaticTask(t *testing.T, f *automaticRuntime, queue, id string, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(queue, id)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %s: wanted %v, got %+v, %v", id, state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Manual entry points use the real protected API. The scheduled entry point
// submits the scheduler's existing task protocol to the same native worker.
func enqueueAutomaticCalculator(t *testing.T, f *automaticRuntime, mode string) calculatordomain.Run {
	t.Helper()
	var path, body string
	switch mode {
	case "single":
		path = "/admin/assets/" + strconv.FormatInt(f.ids[0], 10) + "/pricing/runs"
	case "batch":
		path = "/admin/assets/batch/pricing/runs"
		data, err := json.Marshal(calculatorruns.CollectionRequest{IDs: f.ids})
		if err != nil {
			t.Fatal(err)
		}
		body = string(data)
	case "active":
		path = "/admin/pricing/calculator/runs"
	case "scheduled":
		payload, err := json.Marshal(calculatorqueue.SinglePayload{AssetID: f.ids[0]})
		if err != nil {
			t.Fatal(err)
		}
		info, err := f.queue.EnqueueContext(f.ctx, asynq.NewTask(calculatorqueue.TypeScheduled, payload), asynq.Queue(f.calculatorConfig.Queue), asynq.Timeout(f.calculatorConfig.Timeout), asynq.MaxRetry(0), asynq.Retention(f.calculatorConfig.Retention))
		if err != nil {
			t.Fatal(err)
		}
		return calculatordomain.Run{ID: info.ID, Queue: info.Queue}
	default:
		t.Fatalf("unknown test entry point %q", mode)
	}
	w := request(t, f.router, "POST", path, body, auth.Create)
	var result struct {
		Data calculatorruns.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusAccepted || result.Data.TaskID == "" {
		t.Fatalf("calculator request: %d %s %v", w.Code, w.Body.String(), err)
	}
	return calculatordomain.Run{ID: result.Data.TaskID, Queue: result.Data.Queue}
}

func automaticFollowup(t *testing.T, f *automaticRuntime, run calculatordomain.Run) (*asynq.TaskInfo, *asynq.TaskInfo) {
	t.Helper()
	info := awaitAutomaticTask(t, f, run.Queue, run.ID, asynq.TaskStateCompleted)
	var summary calculatortasks.Result
	if err := json.Unmarshal(info.Result, &summary); err != nil || summary.EventTaskID == "" {
		t.Fatalf("calculator completion: %s %v", info.Result, err)
	}
	if summary.DerivationEventTaskID == "" {
		t.Fatal("derived-price consumer was not requested")
	}
	awaitAutomaticTask(t, f, run.Queue, summary.DerivationEventTaskID, asynq.TaskStateCompleted)
	event := awaitAutomaticTask(t, f, run.Queue, summary.EventTaskID, asynq.TaskStateCompleted)
	var followup struct {
		TaskID string `json:"bubble_task_id"`
		Queue  string `json:"queue"`
	}
	if err := json.Unmarshal(event.Result, &followup); err != nil || followup.Queue != f.config.Queue {
		t.Fatalf("event follow-up: %s %v", event.Result, err)
	}
	return event, awaitAutomaticTask(t, f, followup.Queue, followup.TaskID, asynq.TaskStatePending)
}
