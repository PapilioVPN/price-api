package httpresponse_test

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// These wire fixtures follow Core's installed APIResponse/PagerMeta contracts.
func TestCoreEnvelopeWireContract(t *testing.T) {
	type Item struct {
		Price    int64   `json:"price"`
		Optional *string `json:"optional"`
	}
	for _, tc := range []struct {
		name   string
		write  func(http.ResponseWriter)
		status int
		want   string
	}{
		{"data", func(w http.ResponseWriter) { httpresponse.Data(w, Item{Price: 9007199254740993}) }, 200, `{"success":true,"data":{"price":9007199254740993,"optional":null}}`},
		{"created", func(w http.ResponseWriter) { httpresponse.Created(w, Item{}) }, 201, `{"success":true,"data":{"price":0,"optional":null}}`},
		{"success message code", func(w http.ResponseWriter) {
			httpresponse.Respond(w, http.StatusCreated, httpresponse.Response[Item, struct{}]{Success: true, MessageCode: "asset_created", Data: Item{Price: 1}})
		}, 201, `{"success":true,"message_code":"asset_created","data":{"price":1,"optional":null}}`},
		{"accepted", func(w http.ResponseWriter) {
			httpresponse.Accepted(w, struct {
				Task string `json:"task_id"`
			}{Task: "queued"})
		}, 202, `{"success":true,"data":{"task_id":"queued"}}`},
		{"empty array", func(w http.ResponseWriter) { httpresponse.Data(w, []Item{}) }, 200, `{"success":true,"data":[]}`},
		{"metadata", func(w http.ResponseWriter) {
			httpresponse.WithMeta(w, []int64{9007199254740993}, struct {
				Count int `json:"point_count"`
			}{1})
		}, 200, `{"success":true,"data":[9007199254740993],"meta":{"point_count":1}}`},
		{"error", func(w http.ResponseWriter) { httpresponse.Error(w, 404, httpresponse.NotFound, "Asset not found") }, 404, `{"success":false,"error":{"message_code":"not_found","message":"Asset not found"}}`},
		{"field error", func(w http.ResponseWriter) { httpresponse.Invalid(w, "items[2].code", "Invalid code") }, 400, `{"success":false,"error":{"message_code":"invalid_input","message":"Invalid code","loc":["items",2,"code"],"input":null,"ctx":null,"errors":null}}`},
		{"root error", func(w http.ResponseWriter) { httpresponse.Invalid(w, "", "Check your input") }, 400, `{"success":false,"error":{"message_code":"invalid_input","message":"Check your input","loc":[],"input":null,"ctx":null,"errors":null}}`},
		{"serialization error", func(w http.ResponseWriter) { httpresponse.Data(w, math.NaN()) }, 500, `{"success":false,"error":{"message_code":"server_error","message":"Internal server error"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.write(w)
			if w.Code != tc.status || w.Header().Get("Content-Type") != "application/json" {
				t.Fatal(w.Code, w.Header())
			}
			var got, want map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("Core envelope mismatch", w.Body.String(), tc.want)
			}
		})
	}
}

func TestCorePagerMetadataIncludesFilteredTotalsAndEmptyPages(t *testing.T) {
	for _, tc := range []struct {
		page, perPage int
		total         int64
		pages         int64
		prev, next    bool
	}{
		{1, 3, 10, 4, false, true}, {2, 3, 10, 4, true, true}, {4, 3, 10, 4, true, false}, {51, 2, 50, 25, true, false}, {1, 10, 0, 0, false, false}, {1, 1, 9223372036854775807, 9223372036854775807, false, true},
	} {
		w := httptest.NewRecorder()
		httpresponse.Page(w, []int64{}, tc.page, tc.perPage, tc.total)
		var result httpresponse.Response[[]int64, httpresponse.PagerMeta]
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.Success || result.Data == nil || result.Meta == nil {
			t.Fatal(w.Body.String(), err)
		}
		m := result.Meta
		if m.TotalItems != tc.total || m.TotalPages != tc.pages || m.HasPrev != tc.prev || m.HasNext != tc.next {
			t.Fatal("Core pagination metadata mismatch", m, tc)
		}
		var root map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &root); err != nil || string(root["data"]) != "[]" || len(root) != 3 {
			t.Fatal("pagination is not data/meta", w.Body.String(), err)
		}
	}
}
