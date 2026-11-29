//go:build integration

package configurations_test

import (
	"fmt"
	"net/url"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	loginconfigurations "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/configurations"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPLoginSetsUseOneQueryAtEverySize(t *testing.T) {
	router, pool, counter, _ := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO providers (group_id, title, code, is_active)
		SELECT group_id, 'Provider ' || n, 'P_' || n, FALSE FROM providers CROSS JOIN generate_series(1,100) n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO logins(provider_id, is_active) SELECT id, FALSE FROM providers WHERE code LIKE 'P_%'`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			query := url.Values{}
			for _, id := range ids[:size] {
				query.Add("ids", strconv.FormatInt(id, 10))
			}
			counter.Count.Store(0)
			got := data[[]loginconfigurations.LoginResponse](t, request(t, router, "GET", "/admin/providers/batch/logins?"+query.Encode(), "", auth.Read), 200)
			if len(got) != size || counter.Count.Load() != 1 {
				t.Fatalf("set size=%d queries=%d", len(got), counter.Count.Load())
			}
			seen := make(map[int64]bool)
			for _, item := range got {
				if seen[item.ProviderID] || item.IsActive || item.Steps == nil {
					t.Fatal("set changed inactive state, repeated identities or empty response collections")
				}
				seen[item.ProviderID] = true
			}
			for _, id := range ids[:size] {
				if !seen[id] {
					t.Fatal("set omitted a requested configuration")
				}
			}
		})
	}
	query := fmt.Sprintf("?ids=%d&ids=%d&ids=999999", ids[0], ids[0])
	if got := data[[]loginconfigurations.LoginResponse](t, request(t, router, "GET", "/admin/providers/batch/logins"+query, "", auth.Read), 200); len(got) != 1 {
		t.Fatal("set did not omit duplicates and misses")
	}
	if got := data[[]loginconfigurations.LoginResponse](t, request(t, router, "GET", "/admin/providers/batch/logins?ids=999999", "", auth.Read), 200); got == nil || len(got) != 0 {
		t.Fatal("empty match was not an array")
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("set retained a connection")
	}
}
