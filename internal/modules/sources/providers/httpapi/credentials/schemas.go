package credentials

import (
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

// Request requires values; null clears, while an empty object remains an object.
type Request struct {
	Values nullable.Nullable[map[string]string] `json:"values"`
}

type Response struct {
	ProviderID int64             `json:"provider_id"`
	Values     map[string]string `json:"values"`
}

func credentialsResponse(input domain.Credentials) Response {
	return Response{ProviderID: input.ProviderID, Values: input.Values}
}
