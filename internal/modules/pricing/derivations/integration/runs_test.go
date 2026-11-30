//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/tasks"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestDerivedPriceEventsReadLatestCacheAndPreserveTrace(t *testing.T) {
	f := newDerivedRuntime(t)
	events, err := services.PublishPrice(t.Context(), f.events(), nil, f.base)
	if err != nil || events.BubbleTaskID == "" || events.DerivationTaskID == "" || events.BubbleTaskID == events.DerivationTaskID {
		t.Fatal("independent native events", events, err)
	}
	// Work reads current snapshots after enqueue, rather than stale values in payloads.
	f.base.RunID = "updated-base"
	*f.base.Amounts.Price = 11000000
	if err := f.prices.Save(t.Context(), f.base); err != nil {
		t.Fatal(err)
	}
	f.start(t)
	info := f.await(t, events.DerivationTaskID, asynq.TaskStateCompleted)
	var summary tasks.Result
	if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Assets != 1 || summary.Priced != 1 || summary.EventTaskID == "" || summary.DerivationEventTaskID == "" {
		t.Fatal("result metadata", string(info.Result), err)
	}
	got, err := f.prices.GetPrice(t.Context(), f.targetCode)
	if err != nil || got == nil || got.Amounts.Price == nil || *got.Amounts.Price != 47650000 || got.Derivation == nil || got.Derivation.Source == nil || got.Derivation.Source.RunID != "updated-base" || got.Amounts.Fee == nil || *got.Amounts.Fee != -4000 {
		t.Fatal("fresh derived price/provenance", got, err)
	}
	// The derived price publishes a normal bubble event and a separate dependency event.
	f.await(t, summary.EventTaskID, asynq.TaskStateCompleted)
	leaf := f.await(t, summary.DerivationEventTaskID, asynq.TaskStateCompleted)
	var leafSummary tasks.Result
	if json.Unmarshal(leaf.Result, &leafSummary) != nil || leafSummary.Assets != 0 || leafSummary.EventTaskID != "" || leafSummary.DerivationEventTaskID != "" {
		t.Fatal("leaf emitted more events", string(leaf.Result))
	}
}
func TestManualDerivationRunValidatesBeforeIOAndKeepsPreviousPrice(t *testing.T) {
	f := newDerivedRuntime(t)
	path := derivationRunPath(f.targetCode)
	for _, mask := range []uint64{0, auth.Read, auth.Update, auth.Delete} {
		w := f.post(t, path, "", mask)
		want := 403
		if mask == 0 {
			want = 401
		}
		if w.Code != want || f.queries.Count.Load() != 0 {
			t.Fatal("scope reached SQL", w.Code)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"codes":[]}`, `{"codes":[" "]}`, `{"codes":["x"],"unknown":true}`} {
		if w := f.post(t, "/admin/assets/batch/derivations/runs", body, auth.Create); w.Code != 400 || f.queries.Count.Load() != 0 {
			t.Fatal("invalid batch reached SQL", w.Code, w.Body.String())
		}
	}
	id := receipt(t, f.post(t, path, "", auth.Create))
	if f.queries.Count.Load() != 0 {
		t.Fatal("HTTP read configuration")
	}
	f.start(t)
	f.await(t, id, asynq.TaskStateCompleted)
	first, err := f.prices.GetPrice(t.Context(), f.targetCode)
	if err != nil || first == nil {
		t.Fatal(err)
	}
	if err := f.prices.Client.HDel(t.Context(), "assets:price", f.sourceCode).Err(); err != nil {
		t.Fatal(err)
	}
	id = receipt(t, f.post(t, path, "", auth.Create))
	info := f.await(t, id, asynq.TaskStateCompleted)
	var summary tasks.Result
	if json.Unmarshal(info.Result, &summary) != nil || summary.Unavailable != 1 || summary.EventTaskID != "" || summary.DerivationEventTaskID != "" {
		t.Fatal("failed calculation emitted success", string(info.Result))
	}
	latest, err := f.prices.GetLatestRun(t.Context(), f.targetCode)
	if err != nil || latest == nil || latest.Status != pricedomain.StatusUnavailable {
		t.Fatal("latest attempt", err)
	}
	preserved, err := f.prices.GetPrice(t.Context(), f.targetCode)
	if err != nil || preserved == nil || preserved.RunID != first.RunID {
		t.Fatal("last success removed", err)
	}
}
func TestDerivationCycleStopsAndErrorsAreSanitized(t *testing.T) {
	f := newDerivedRuntime(t)
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO asset_derivations(asset_code,source_asset_code,multiplier,divisor,rounding_increment)VALUES($1,$2,'1','1',1)", f.sourceCode, f.targetCode); err != nil {
		t.Fatal(err)
	}
	event, err := f.events().PublishDerivationSourceSaved(t.Context(), f.sourceCode)
	if err != nil {
		t.Fatal(err)
	}
	f.start(t)
	first := f.await(t, event.ID, asynq.TaskStateCompleted)
	var summary tasks.Result
	if json.Unmarshal(first.Result, &summary) != nil || summary.DerivationEventTaskID == "" {
		t.Fatal(string(first.Result))
	}
	second := f.await(t, summary.DerivationEventTaskID, asynq.TaskStateCompleted)
	if json.Unmarshal(second.Result, &summary) != nil || summary.Errors != 1 {
		t.Fatal("cycle did not terminate", string(second.Result))
	}
	attempt, err := f.prices.GetLatestRun(t.Context(), f.sourceCode)
	if err != nil || attempt == nil || attempt.Error == nil || attempt.Error.Kind != "circular_dependency" {
		t.Fatal("cycle diagnostic", err)
	}
	for _, payload := range []string{`null`, `{"asset_code":""}`, `{"asset_code":"x","secret":"never-publish"}`} {
		info, err := f.queue.Enqueue(asynq.NewTask("pricing:derivations:single", []byte(payload)), asynq.Queue(f.config.Queue), asynq.MaxRetry(0))
		if err != nil {
			t.Fatal(err)
		}
		failed := f.await(t, info.ID, asynq.TaskStateArchived)
		if strings.Contains(failed.LastErr, "never-publish") || !strings.Contains(failed.LastErr, "invalid") {
			t.Fatal("unsafe task failure", failed.LastErr)
		}
	}
}

func TestManualDerivationCollectionsAndActiveUseNativeWorkers(t *testing.T) {
	f := newDerivedRuntime(t)
	codes := make([]string, 100)
	codes[0] = f.targetCode
	for i := 1; i < 100; i++ {
		codes[i] = fmt.Sprintf("%s-%d", f.targetCode, i)
	}
	if _, err := f.pool.Exec(t.Context(), `WITH a AS (INSERT INTO assets(title,code)SELECT 'Derived',code FROM unnest($1::text[])code RETURNING code)
 INSERT INTO asset_derivations(asset_code,source_asset_code,multiplier,divisor,rounding_increment)SELECT code,$2,'4.331802','1',1000 FROM a`, codes[1:], f.sourceCode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			_ = f.prices.Client.HDel(context.Background(), key, codes...).Err()
		}
	})
	f.start(t)
	for _, size := range []int{1, 10, 100} {
		body, err := json.Marshal(map[string]any{"codes": codes[:size]})
		if err != nil {
			t.Fatal(err)
		}
		id := receipt(t, f.post(t, "/admin/assets/batch/derivations/runs", string(body), auth.Create))
		info := f.await(t, id, asynq.TaskStateCompleted)
		var summary tasks.Result
		if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Assets != size || summary.Priced != size {
			t.Fatal("native collection", size, string(info.Result), err)
		}
	}
	id := receipt(t, f.post(t, "/admin/pricing/derivations/runs", "", auth.Create))
	info := f.await(t, id, asynq.TaskStateCompleted)
	var summary tasks.Result
	if json.Unmarshal(info.Result, &summary) != nil || summary.Assets != 100 || summary.Priced != 100 {
		t.Fatal("active set was paginated", string(info.Result))
	}
}

func TestManualSourceRequestsUseTheEventExecutionPath(t *testing.T) {
	f := newDerivedRuntime(t)
	scalar := "/admin/pricing/derivations/source-assets/codes/" + url.PathEscape(f.sourceCode) + "/runs"
	bulk := "/admin/pricing/derivations/source-assets/batch/runs"
	one := receipt(t, f.post(t, scalar, "", auth.Create))
	body, _ := json.Marshal(map[string]any{"codes": []string{f.sourceCode, f.sourceCode}})
	many := receipt(t, f.post(t, bulk, string(body), auth.Create))
	if f.queries.Count.Load() != 0 {
		t.Fatal("source request read configuration")
	}
	f.start(t)
	for _, id := range []string{one, many} {
		info := f.await(t, id, asynq.TaskStateCompleted)
		var summary tasks.Result
		if json.Unmarshal(info.Result, &summary) != nil || summary.Assets != 1 || summary.Priced != 1 {
			t.Fatal("source execution did not use native aggregate", string(info.Result))
		}
	}
}

func TestDerivationKeepsStoredPriceAndRunCountsWhenEventQueueFails(t *testing.T) {
	f := newDerivedRuntime(t)
	id := receipt(t, f.post(t, derivationRunPath(f.targetCode), "", auth.Create))
	if err := f.queue.Close(); err != nil {
		t.Fatal(err)
	}
	f.start(t)
	info := f.await(t, id, asynq.TaskStateArchived)
	var summary tasks.Result
	if json.Unmarshal(info.Result, &summary) != nil || summary.Assets != 1 || summary.Priced != 1 || summary.EventTaskID != "" || summary.DerivationEventTaskID != "" {
		t.Fatal("stored outcome lost after publication failure", string(info.Result))
	}
	value, err := f.prices.GetPrice(t.Context(), f.targetCode)
	if err != nil || value == nil || value.Amounts.Price == nil || *value.Amounts.Price != 43318000 {
		t.Fatal("publication failure discarded committed price", err)
	}
	if !strings.Contains(info.LastErr, "prices stored") || strings.Contains(info.LastErr, "closed") || strings.Contains(info.LastErr, "redis") {
		t.Fatal("publication failure was hidden or leaked native details", info.LastErr)
	}
}
