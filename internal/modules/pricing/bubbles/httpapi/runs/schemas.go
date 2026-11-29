package runs

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Response struct {
	TaskID string `json:"task_id"`
	Queue  string `json:"queue"`
}

func accepted(w http.ResponseWriter, run domain.Run) {
	httpresponse.Accepted(w, Response{TaskID: run.ID, Queue: run.Queue})
}

type CollectionRequest struct {
	Codes []string `json:"codes"`
}
