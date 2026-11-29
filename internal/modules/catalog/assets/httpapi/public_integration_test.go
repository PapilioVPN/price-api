//go:build integration

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	publiccatalog "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/httpapi/public"
	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func TestPublicCatalogOnlyExposesVisibleDisplayFields(t *testing.T) {
	router, pool, counter := fixture(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO assets(title,code,is_active,is_hidden,color,icon_url,priority) VALUES
 ('Second','TWO',true,false,NULL,NULL,2),('Inactive','INACTIVE',false,false,NULL,NULL,0),('Hidden','HIDDEN',true,true,NULL,NULL,0),('Gold','GOLD_18',true,false,'#ffd700','/gold.svg',1)`); err != nil {
		t.Fatal(err)
	}
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/assets", nil))
		return w
	}
	counter.Count.Store(0)
	w := get()
	var result httpresponse.Response[[]publiccatalog.Entry, struct{}]
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || !result.Success || len(result.Data) != 2 || counter.Count.Load() != 1 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	if result.Data[0].Code != "GOLD_18" || result.Data[0].IconURL == nil || *result.Data[0].IconURL != "/gold.svg" || result.Data[1].Color != nil || result.Data[1].IconURL != nil {
		t.Fatal(result)
	}
	var wire struct {
		Data []map[string]json.RawMessage `json:"data"`
		Meta json.RawMessage              `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Meta != nil || len(wire.Data[0]) != 4 || wire.Data[0]["title"] == nil || wire.Data[0]["code"] == nil || wire.Data[0]["color"] == nil || wire.Data[0]["icon_url"] == nil {
		t.Fatal("catalog leaked fields or paging", w.Body.String())
	}
	repo := assetstore.Repository{DB: pool}
	active, hidden := true, true
	for _, tc := range []struct {
		active, hidden *bool
		count          int
	}{{nil, nil, 4}, {&active, nil, 3}, {nil, &hidden, 1}, {&active, &hidden, 1}} {
		counter.Count.Store(0)
		entries, err := repo.GetAll(t.Context(), tc.active, tc.hidden)
		if err != nil || len(entries) != tc.count || counter.Count.Load() != 1 {
			t.Fatal("optional GetAll filters", entries, err)
		}
	}
	var id int64
	if err := pool.QueryRow(t.Context(), "SELECT id FROM assets WHERE code='GOLD_18'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, state := range []bool{true, false} {
		w = request(t, router, "PATCH", fmt.Sprintf("/admin/assets/%d", id), fmt.Sprintf(`{"is_hidden":%t}`, state), auth.Update)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var stored struct {
			Data struct {
				IsHidden bool `json:"is_hidden"`
				IsActive bool `json:"is_active"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &stored); err != nil || stored.Data.IsHidden != state || !stored.Data.IsActive {
			t.Fatal("visibility changed activity", w.Body.String(), err)
		}
		w = get()
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Data) != map[bool]int{true: 1, false: 2}[state] {
			t.Fatal(w.Body.String(), err)
		}
	}
	counter.Count.Store(0)
	w = request(t, router, "PATCH", fmt.Sprintf("/admin/assets/%d", id), `{"is_hidden":null}`, auth.Update)
	if w.Code != 400 || counter.Count.Load() != 0 {
		t.Fatal("null visibility reached SQL", w.Code, w.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("catalog retained a connection")
	}
}
