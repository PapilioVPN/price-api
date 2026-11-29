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

	grouphttp "github.com/PapilioVPN/price-api/internal/modules/sources/groups/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPGroupCollectionQueryCountsStayConstant(t *testing.T) {
	router, pool, counter := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO source_groups (title, code, is_active)
		SELECT 'Group ' || n, 'CODE_' || n, n % 2 = 0 FROM generate_series(1, 100) AS n RETURNING id`)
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
			for _, path := range []string{"/admin/source-groups/batch?" + byID.Encode(), "/admin/source-groups/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]grouphttp.GroupResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set read: items=%d queries=%d", len(items), counter.Count.Load())
				}
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[grouphttp.GroupResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/source-groups?per_page=%d", size), "", auth.Read), 200)
			if page.Meta.HasPrev || page.Meta.TotalPages != (page.Meta.TotalItems+int64(size)-1)/int64(size) || len(page.Data) != size || page.Meta.TotalItems != 100 || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d", page, counter.Count.Load())
			}
			for i, item := range page.Data {
				if item.ID != ids[i] {
					t.Fatalf("page lost ID ordering: %+v", page.Data)
				}
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("HTTP collection retained a pooled connection")
			}
		})
	}
	counter.Count.Store(0)
	second := testutil.ReadPage[grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 100 || len(second.Data) != 3 || counter.Count.Load() != 2 {
		t.Fatalf("second page lost its bounds or total: %+v queries=%d", second, counter.Count.Load())
	}
	for i, item := range second.Data {
		if item.Code != fmt.Sprintf("CODE_%d", i+4) {
			t.Fatalf("service did not convert page 2 to the correct offset: %+v", second.Data)
		}
	}
	page := testutil.ReadPage[grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups?q=CODE_&is_active=false&page=51", "", auth.Read), 200)
	if page.Meta.TotalItems != 50 || page.Data == nil || len(page.Data) != 0 || page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || !page.Meta.HasPrev || page.Meta.HasNext {
		t.Fatalf("empty page lost total or configured defaults: %+v", page)
	}
	items := data[[]grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups/codes?codes=CODE_1&codes=CODE_1&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].Code != "CODE_1" || items[0].IsActive {
		t.Fatalf("set lost inactive definition or repeated a duplicate: %+v", items)
	}
	items = data[[]grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups/codes?codes=missing", "", auth.Read), 200)
	if items == nil || len(items) != 0 {
		t.Fatalf("empty match must be a JSON array: %+v", items)
	}
}

func TestHTTPGroupPagesUseLiteralSearchAndActivity(t *testing.T) {
	router, pool, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO source_groups (title, code, is_active) VALUES
		('Gold 50%_\', 'GOLD', false), ('Silver', 'SILVER', true), ('Gold', 'gold', true)`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		query string
		total int64
		code  string
	}{
		{"q=GoLd&is_active=false", 1, "GOLD"},
		{"per_page=1&page=2", 3, "SILVER"},
		{"q=" + url.QueryEscape(`%_\`), 1, "GOLD"},
		{"q=" + url.QueryEscape("x' OR true--"), 0, ""},
	} {
		page := testutil.ReadPage[grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups?"+test.query, "", auth.Read), 200)
		if page.Meta.TotalItems != test.total || (test.code == "" && len(page.Data) != 0) ||
			(test.code != "" && (len(page.Data) != 1 || page.Data[0].Code != test.code)) {
			t.Fatalf("literal search/activity/page: %s => %+v", test.query, page)
		}
	}
}

func TestHTTPGroupCollectionLimitsRejectBeforeStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, path := range []string{
		"/admin/source-groups/batch", "/admin/source-groups/codes", "/admin/source-groups/batch?ids=abc", "/admin/source-groups/batch?ids=0",
		"/admin/source-groups/codes?codes=", "/admin/source-groups?limit=1", "/admin/source-groups?offset=0",
		"/admin/source-groups?page=-1", "/admin/source-groups?per_page=-1",
		"/admin/source-groups?page=9223372036854775807&per_page=100",
		"/admin/source-groups?per_page=101", "/admin/source-groups?per_page=0",
		"/admin/source-groups?per_page=bad", "/admin/source-groups?page=0", "/admin/source-groups?page=bad", "/admin/source-groups?is_active=bad",
		"/admin/source-groups/codes?" + strings.Repeat("codes=GOLD&", 101),
		"/admin/source-groups/batch?" + strings.Repeat("ids=1&", 101),
	} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid query reached storage: %s status=%d queries=%d", path, response.Code, counter.Count.Load())
		}
	}
}

func TestHTTPGroupPermissionsPrecedeParsingAndStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, test := range []struct {
		method, path string
		wrong        uint64
	}{
		{"GET", "/admin/source-groups", auth.Create},
		{"GET", "/admin/source-groups/1", auth.Update},
		{"GET", "/admin/source-groups/codes/GOLD", auth.Delete},
		{"GET", "/admin/source-groups/batch?ids=1", auth.Create},
		{"GET", "/admin/source-groups/codes?codes=GOLD", auth.Create},
		{"POST", "/admin/source-groups", auth.Read},
		{"PATCH", "/admin/source-groups/1", auth.Read},
		{"DELETE", "/admin/source-groups/1", auth.Read},
	} {
		for _, authorization := range []string{"", "Bearer " + token(t, "system", 15), "Bearer " + token(t, "source-pricing", test.wrong)} {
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
