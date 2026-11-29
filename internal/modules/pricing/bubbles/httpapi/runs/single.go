package runs

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/commands"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
)

type Single struct{ Service commands.SingleRuns }

func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	code, ok := readCode(w, r)
	if !ok {
		return
	}
	run, err := h.Service.Create(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	accepted(w, run)
}
