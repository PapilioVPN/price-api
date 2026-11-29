package runs

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/commands"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Handler struct{ Service commands.Runs }

// Create accepts asynchronous work; no remote HTTP is performed in this request.
func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	run, err := h.Service.Create(r.Context(), id)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Accepted(w, Response{TaskID: run.ID, Queue: run.Queue})
}
