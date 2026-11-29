package credentials

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Collection uses the independent native provider-set read, including unset credentials.
type Collection struct {
	Service      services.CredentialCollection
	MaxBatchSize int
}

func (h Collection) GetByProviderIDs(w http.ResponseWriter, r *http.Request) {
	ids, ok := httprequest.IDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	credentials, err := h.Service.GetByProviderIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	items := make([]Response, len(credentials))
	for i, value := range credentials {
		items[i] = credentialsResponse(value)
	}
	httpresponse.Data(w, items)
}
