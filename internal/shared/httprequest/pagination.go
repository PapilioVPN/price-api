package httprequest

import (
	"net/http"
	"strconv"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// ReadPagination decodes page/per_page with configured defaults and size bounds.
// The owning service validates positive values and converts them to storage bounds.
func ReadPagination(w http.ResponseWriter, r *http.Request, defaultPerPage, maxPerPage int) (page, perPage int, ok bool) {
	query := r.URL.Query()
	if query.Has("limit") || query.Has("offset") {
		httpresponse.Invalid(w, "", "Use page and per_page for pagination")
		return 0, 0, false
	}
	page, perPage = 1, defaultPerPage
	for _, field := range []struct {
		name   string
		target *int
	}{{"page", &page}, {"per_page", &perPage}} {
		if query.Has(field.name) {
			value, err := strconv.Atoi(query.Get(field.name))
			if err != nil {
				httpresponse.Invalid(w, field.name, "Invalid "+field.name)
				return 0, 0, false
			}
			*field.target = value
		}
	}
	if perPage > maxPerPage {
		httpresponse.Invalid(w, "per_page", "per_page exceeds the configured maximum")
		return 0, 0, false
	}
	return page, perPage, true
}
