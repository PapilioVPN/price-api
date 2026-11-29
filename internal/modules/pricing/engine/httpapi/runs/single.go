package runs

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/commands"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
)

type Single struct{ Service commands.SingleRuns }

func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "fetcher_id"))
	if !ok {
		return
	}
	run, err := h.Service.Create(r.Context(), id)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	accepted(w, run)
}
