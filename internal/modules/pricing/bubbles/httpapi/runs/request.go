package runs

import (
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func readCode(w http.ResponseWriter, r *http.Request) (string, bool) {
	code := chi.URLParam(r, "bubble_code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid bubble code")
			return "", false
		}
	}
	return code, true
}
