//go:build integration

package httpapi_test

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	bubblehttp "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPBubbleCollectionQueryCountsStayConstant(t *testing.T) {
	router, pool, counter := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO bubbles (title, code, is_active, priority)
		SELECT 'Bubble ' || n, 'CODE_' || n, n % 2 = 0, n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			byID, byCode := url.Values{}, url.Values{}
			for i := range size {
				byID.Add("ids", strconv.FormatInt(ids[i], 10))
				byCode.Add("codes", fmt.Sprintf("CODE_%d", i+1))
			}
			for _, path := range []string{"/admin/bubbles/batch?" + byID.Encode(), "/admin/bubbles/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]bubblehttp.BubbleResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set read: items=%d queries=%d", len(items), counter.Count.Load())
				}
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[bubblehttp.BubbleResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/bubbles?per_page=%d", size), "", auth.Read), 200)
			if page.Meta.HasPrev || page.Meta.TotalPages != (page.Meta.TotalItems+int64(size)-1)/int64(size) || len(page.Data) != size || page.Meta.TotalItems != 100 || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d", page, counter.Count.Load())
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("HTTP collection retained a pooled connection")
			}
		})
	}
	counter.Count.Store(0)
	second := testutil.ReadPage[bubblehttp.BubbleResponse](t, request(t, router, "GET", "/admin/bubbles?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 100 || len(second.Data) != 3 || counter.Count.Load() != 2 {
		t.Fatalf("second page lost its bounds or total: %+v queries=%d", second, counter.Count.Load())
	}
	for i, item := range second.Data {
		if item.Code != fmt.Sprintf("CODE_%d", i+4) {
			t.Fatalf("service did not convert page 2 to the correct offset: %+v", second.Data)
		}
	}
	page := testutil.ReadPage[bubblehttp.BubbleResponse](t, request(t, router, "GET", "/admin/bubbles?q=CODE_&is_active=false&page=51", "", auth.Read), 200)
	if page.Meta.TotalItems != 50 || page.Data == nil || len(page.Data) != 0 || page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || !page.Meta.HasPrev || page.Meta.HasNext {
		t.Fatalf("empty page lost total or configured defaults: %+v", page)
	}
	items := data[[]bubblehttp.BubbleResponse](t, request(t, router, "GET", "/admin/bubbles/codes?codes=CODE_1&codes=CODE_1&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].Code != "CODE_1" || items[0].IsActive {
		t.Fatalf("set lost inactive definition or repeated a duplicate: %+v", items)
	}
	items = data[[]bubblehttp.BubbleResponse](t, request(t, router, "GET", "/admin/bubbles/codes?codes=missing", "", auth.Read), 200)
	if items == nil || len(items) != 0 {
		t.Fatalf("empty match must be a JSON array: %+v", items)
	}
}

func TestHTTPBubbleCollectionLimitsRejectBeforeStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, path := range []string{
		"/admin/bubbles/batch", "/admin/bubbles/codes", "/admin/bubbles/batch?ids=abc", "/admin/bubbles/batch?ids=0",
		"/admin/bubbles/codes?codes=", "/admin/bubbles?limit=1", "/admin/bubbles?offset=0",
		"/admin/bubbles?page=-1", "/admin/bubbles?per_page=-1",
		"/admin/bubbles?page=9223372036854775807&per_page=100",
		"/admin/bubbles?per_page=101", "/admin/bubbles?per_page=0",
		"/admin/bubbles?per_page=bad", "/admin/bubbles?page=0", "/admin/bubbles?page=bad", "/admin/bubbles?is_active=bad",
		"/admin/bubbles/codes?" + strings.Repeat("codes=GOLD&", 101),
		"/admin/bubbles/batch?" + strings.Repeat("ids=1&", 101),
	} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid query reached storage: %s status=%d queries=%d", path, response.Code, counter.Count.Load())
		}
	}
}

func TestHTTPBubblePermissionsPrecedeParsingAndStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, test := range []struct {
		method, path string
		wrong        uint64
	}{
		{"GET", "/admin/bubbles", auth.Create},
		{"GET", "/admin/bubbles/1", auth.Update},
		{"GET", "/admin/bubbles/codes/GOLD", auth.Delete},
		{"GET", "/admin/bubbles/batch?ids=1", auth.Create},
		{"GET", "/admin/bubbles/codes?codes=GOLD", auth.Create},
		{"POST", "/admin/bubbles", auth.Read},
		{"PATCH", "/admin/bubbles/1", auth.Read},
		{"DELETE", "/admin/bubbles/1", auth.Read},
	} {
		for _, authorization := range []string{"", "Bearer " + token(t, "system", 15), "Bearer " + token(t, "pricing", test.wrong)} {
			req := httptest.NewRequest(test.method, test.path, strings.NewReader("invalid body"))
			req.Header.Set("Authorization", authorization)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			want := 403
			if authorization == "" {
				want = 401
			}
			if response.Code != want || counter.Count.Load() != 0 {
				t.Fatalf("authorization did not precede parsing/storage: %s %s status=%d queries=%d", test.method, test.path, response.Code, counter.Count.Load())
			}
		}
	}
}
