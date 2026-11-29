package httpapi

import (
	"net/http"
	"strconv"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func readID(w http.ResponseWriter, value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		httpresponse.Invalid(w, "id", "Invalid bubble ID")
		return 0, false
	}
	return id, true
}
