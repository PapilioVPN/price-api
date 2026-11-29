package history

import (
	"net/http"
	"net/url"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func chartType(w http.ResponseWriter, r *http.Request) (string, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		httpresponse.Invalid(w, "type", "Invalid chart query")
		return "", false
	}
	values := query["type"]
	if len(query) != 1 || len(values) != 1 || values[0] == "" {
		httpresponse.Invalid(w, "type", "Expected one chart type")
		return "", false
	}
	return values[0], true
}
