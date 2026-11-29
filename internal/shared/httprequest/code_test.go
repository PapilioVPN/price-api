package httprequest_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/go-chi/chi/v5"
)

func TestExactPriceCodePathsAndSets(t *testing.T) {
	router := chi.NewRouter()
	var actual string
	router.Get("/codes/{code}/price", func(w http.ResponseWriter, r *http.Request) {
		if code, ok := httprequest.Code(w, r, "code"); ok {
			actual = code
		}
	})
	for _, code := range []string{"GOLD", "gold", "طلای ۱۸", "A/B%2F", "%", "a?b+c", strings.Repeat("ط", 55)} {
		w := httptest.NewRecorder()
		actual = ""
		router.ServeHTTP(w, httptest.NewRequest("GET", "/codes/"+url.PathEscape(code)+"/price", nil))
		if w.Code != 200 || actual != code {
			t.Fatalf("%q: code=%d actual=%q", code, w.Code, actual)
		}
	}
	for _, query := range []string{"", "codes=", "codes=+", "codes=" + strings.Repeat("a", 56), "codes=a&codes=b&codes=c"} {
		w := httptest.NewRecorder()
		if _, ok := httprequest.Codes(w, httptest.NewRequest("GET", "/?"+query, nil), 2); ok || w.Code != 400 {
			t.Fatalf("accepted %q", query)
		}
	}
	w := httptest.NewRecorder()
	codes, ok := httprequest.Codes(w, httptest.NewRequest("GET", "/?codes=GOLD&codes=GOLD&codes=gold", nil), 3)
	if !ok || len(codes) != 2 || codes[0] != "GOLD" || codes[1] != "gold" {
		t.Fatalf("set: %v", codes)
	}
}
