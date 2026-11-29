package httpapi

import (
	"net/http"
	"strconv"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func readID(w http.ResponseWriter, value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Invalid(w, "id", "Invalid ID")
		return 0, false
	}
	return id, true
}

func readIDs(w http.ResponseWriter, values []string, maxSize int) ([]int64, bool) {
	if len(values) == 0 || len(values) > maxSize {
		httpresponse.Invalid(w, "ids", "Invalid ID set size")
		return nil, false
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, ok := readID(w, value)
		if !ok {
			return nil, false
		}
		ids[i] = id
	}
	return ids, true
}
