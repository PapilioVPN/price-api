//go:build integration

package settings_test

import (
	"fmt"
	"net/url"
	"testing"

	bubbleresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestBubbleSettingsHTTPNativeSetsAndCompleteSnapshot(t *testing.T) {
	router, pool, counter := fixture(t)
	if got := data[[]bubbleresponse.Settings](t, request(t, router, "GET", allPath, "", auth.Read)); got == nil || len(got) != 0 {
		t.Fatal("empty snapshot must be an array", got)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		SELECT 'B'||lpad(n::text,3,'0'),ARRAY['XAU'],'median','[{"GroupCode":"WORLD","Priority":0}]'::jsonb FROM generate_series(1,123) n`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		query := url.Values{}
		for i := 1; i <= size; i++ {
			query.Add("codes", fmt.Sprintf("B%03d", i))
		}
		counter.Count.Store(0)
		if got := data[[]bubbleresponse.Settings](t, request(t, router, "GET", batchPath+"?"+query.Encode(), "", auth.Read)); len(got) != size {
			t.Fatal("set changed result count", size, len(got))
		}
		queries(t, pool, counter, 1)
	}
	if got := data[[]bubbleresponse.Settings](t, request(t, router, "GET", batchPath+"?codes=B001&codes=B001&codes=missing", "", auth.Read)); len(got) != 1 {
		t.Fatal("missing or duplicate code added rows", got)
	}
	queries(t, pool, counter, 1)
	if got := data[[]bubbleresponse.Settings](t, request(t, router, "GET", batchPath+"?codes=missing", "", auth.Read)); got == nil || len(got) != 0 {
		t.Fatal("missing set must be an empty array", got)
	}
	queries(t, pool, counter, 1)
	all := data[[]bubbleresponse.Settings](t, request(t, router, "GET", allPath, "", auth.Read))
	if len(all) != 123 || all[0].BubbleCode != "B001" || all[122].BubbleCode != "B123" {
		t.Fatal("snapshot paginated or unordered", len(all))
	}
	queries(t, pool, counter, 1)
}
