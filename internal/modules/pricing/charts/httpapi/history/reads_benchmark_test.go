//go:build integration

package history_test

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
)

// BenchmarkChartHistory measures real loopback HTTP, auth, native SQL/Redis,
// materialization, Go rollup and JSON. Synthetic seeding is excluded. Cache state
// is uncontrolled (no server/OS cache flushing); connections get one warm-up.
// B/op includes the in-process HTTP client as well as the server. Run without
// -race for performance measurements; the same benchmark can be race-checked.
func BenchmarkChartHistory(b *testing.B) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		b.Skip("Heavy chart benchmarks run only through the manual GitHub Actions workflow")
	}
	f := newChartBenchmark(b)
	for _, series := range []int{1, 10, 30} {
		b.Run(fmt.Sprintf("series_%02d", series), func(b *testing.B) {
			f.seed(b, series)
			for _, kind := range []string{"daily", "weekly", "monthly", "six_monthly", "yearly"} {
				for _, owner := range []string{"asset", "source"} {
					for _, shape := range []string{"line", "candles"} {
						b.Run(kind+"/"+owner+"/"+shape, func(b *testing.B) { f.measure(b, series, kind, owner, shape, false) })
					}
				}
			}
			if series == 30 {
				for _, kind := range []string{"daily", "yearly"} {
					for _, owner := range []string{"asset", "source"} {
						b.Run(kind+"/"+owner+"/line_parallel", func(b *testing.B) { f.measure(b, series, kind, owner, "line", true) })
					}
				}
			}
			f.explain(b, false)
			f.explain(b, true)
		})
	}
}

func (f *chartBenchmarkFixture) path(id int, kind, owner, shape string) string {
	if owner == "asset" {
		return fmt.Sprintf("%s/admin/assets/%d/charts/%s?type=%s", f.url, id, shape, kind)
	}
	return fmt.Sprintf("%s/admin/providers/%d/symbols/1/charts/%s?type=%s", f.url, id, shape, kind)
}

func (f *chartBenchmarkFixture) measure(b *testing.B, series int, kind, owner, shape string, parallel bool) {
	b.Helper()
	// Check an actual successful response and exact integer metadata before timing.
	request, err := http.NewRequestWithContext(b.Context(), http.MethodGet, f.path(1, kind, owner, shape), nil)
	if err != nil {
		b.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+f.token)
	response, err := f.client.Do(request)
	if err != nil {
		b.Fatal(err)
	}
	var probe struct {
		Data []struct {
			Timestamp int64  `json:"timestamp"`
			Value     *int64 `json:"value"`
			Open      *int64 `json:"open"`
			Close     *int64 `json:"close"`
		} `json:"data"`
		Meta history.Metadata `json:"meta"`
	}
	decodeErr := json.NewDecoder(response.Body).Decode(&probe)
	closeErr := response.Body.Close()
	if response.StatusCode != http.StatusOK || decodeErr != nil || closeErr != nil || len(probe.Data) == 0 || probe.Meta.PointCount != int64(len(probe.Data)) || probe.Meta.Type != kind || probe.Meta.Open == nil || *probe.Meta.Open < 9007199254740993 {
		b.Fatalf("invalid warm-up response: status=%d decode=%v close=%v meta=%+v", response.StatusCode, decodeErr, closeErr, probe.Meta)
	}
	for i, point := range probe.Data {
		price := point.Value
		if shape == "candles" {
			price = point.Close
		}
		if price == nil || *price < 9007199254740993 || i > 0 && point.Timestamp <= probe.Data[i-1].Timestamp {
			b.Fatal("invalid chart precision or ordering")
		}
	}
	f.sql.Count.Store(0)
	f.redis.Reset()
	f.store.rows.Store(0)
	before := f.pool.Stat()
	latencies := make([]int64, b.N)
	var next, failures, bytes, done atomic.Int64
	var statusMu sync.Mutex
	statuses := map[int]int64{}
	run := func() {
		index := next.Add(1) - 1
		started := time.Now()
		request, err := http.NewRequestWithContext(b.Context(), http.MethodGet, f.path(int(index%int64(series))+1, kind, owner, shape), nil)
		var status int
		var count int64
		if err == nil {
			request.Header.Set("Authorization", "Bearer "+f.token)
			response, requestErr := f.client.Do(request)
			err = requestErr
			if response != nil {
				status = response.StatusCode
				count, requestErr = io.Copy(io.Discard, response.Body)
				closeErr := response.Body.Close()
				if err == nil {
					err = requestErr
				}
				if err == nil {
					err = closeErr
				}
			}
		}
		latencies[index] = time.Since(started).Nanoseconds()
		done.Add(1)
		bytes.Add(count)
		if err != nil || status != http.StatusOK {
			failures.Add(1)
		}
		statusMu.Lock()
		statuses[status]++
		statusMu.Unlock()
	}
	b.ReportAllocs()
	b.ResetTimer()
	if parallel {
		// Native RunParallel uses GOMAXPROCS clients with the default parallelism.
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				run()
			}
		})
	} else {
		for i := 0; i < b.N; i++ {
			run()
		}
	}
	b.StopTimer()
	after := f.pool.Stat()
	if done.Load() != int64(b.N) {
		b.Fatal("incomplete benchmark sample")
	}
	slices.Sort(latencies)
	percentile := func(q float64) float64 {
		return float64(latencies[int(math.Ceil(q*float64(len(latencies))))-1]) / float64(time.Millisecond)
	}
	b.ReportMetric(percentile(.50), "p50-ms")
	b.ReportMetric(percentile(.95), "p95-ms")
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "req/s")
	b.ReportMetric(float64(f.sql.Count.Load())/float64(b.N), "sql/op")
	b.ReportMetric(float64(f.redis.Single.Load()+f.redis.Pipelines.Load())/float64(b.N), "redis/op")
	b.ReportMetric(float64(f.store.rows.Load())/float64(b.N), "input-rows/op")
	b.ReportMetric(float64(bytes.Load())/float64(b.N), "response-B/op")
	b.ReportMetric(float64(failures.Load())/float64(b.N), "failed/op")
	b.ReportMetric(float64(after.EmptyAcquireWaitTime()-before.EmptyAcquireWaitTime())/float64(time.Millisecond)/float64(b.N), "pg-wait-ms/op")
	clients := 1
	if parallel {
		clients = runtime.GOMAXPROCS(0)
	}
	b.ReportMetric(float64(clients), "clients")
	if f.redis.Transactions.Load() != 0 {
		b.Fatal("chart GET wrote Redis")
	}
	if failures.Load() == 0 && f.sql.Count.Load() != 3*int64(b.N) {
		b.Fatal("chart SQL count changed", f.sql.Count.Load())
	}
	b.Logf("series=%d; kind=%s; owner=%s; shape=%s; clients=%d; statuses=%v; failed=%d/%d", series, kind, owner, shape, clients, statuses, failures.Load(), b.N)
}
