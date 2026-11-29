package configurations

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Collection struct {
	Service      services.Collection
	MaxBatchSize int
}

func (h Collection) GetByProviderIDs(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["ids"]
	if len(values) == 0 || len(values) > h.MaxBatchSize {
		httpresponse.Invalid(w, "ids", "Invalid ID set size")
		return
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, ok := httprequest.ID(w, value)
		if !ok {
			return
		}
		ids[i] = id
	}
	logins, err := h.Service.GetByProviderIDs(r.Context(), ids)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	items := make([]LoginResponse, len(logins))
	for i, login := range logins {
		items[i] = loginResponse(login)
	}
	httpresponse.Data(w, items)
}
