package httprequest

import (
	"net/http"
	"strconv"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// ID parses one positive decimal identity without normalization.
func ID(w http.ResponseWriter, value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Invalid(w, "id", "Invalid ID")
		return 0, false
	}
	return id, true
}

// IDs parses a bounded requested set before any deduplication.
func IDs(w http.ResponseWriter, values []string, maxSize int) ([]int64, bool) {
	if len(values) == 0 || len(values) > maxSize {
		httpresponse.Invalid(w, "ids", "Invalid ID set size")
		return nil, false
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, ok := ID(w, value)
		if !ok {
			return nil, false
		}
		ids[i] = id
	}
	return ids, true
}
