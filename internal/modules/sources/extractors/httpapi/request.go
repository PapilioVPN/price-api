package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Nullable decodes its value separately; retain strict nested decoding for PATCH.
func (f *Fields) UnmarshalJSON(data []byte) error {
	type wire Fields
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*wire)(f))
}

func (f *Field) configuration() *domain.Field {
	if f == nil {
		return nil
	}
	return &domain.Field{Path: f.Path, OnMissing: f.OnMissing}
}

func (f Fields) configuration() domain.Fields {
	return domain.Fields{Price: f.Price.configuration(), BuyPrice: f.BuyPrice.configuration(),
		SellPrice: f.SellPrice.configuration(), Fee: f.Fee.configuration()}
}

func (r CreateRequest) input() domain.CreateInput {
	return domain.CreateInput{FetcherID: r.FetcherID, SymbolID: r.SymbolID, Code: r.Code, Title: r.Title,
		IsActive: r.IsActive, Format: r.Format, Fields: r.Fields.configuration()}
}

func (r UpdateRequest) changes() domain.Changes {
	result := domain.Changes{Title: r.Title, IsActive: r.IsActive, Format: r.Format}
	if r.Fields.IsNull() {
		result.Fields.SetNull()
	} else if r.Fields.IsSpecified() {
		result.Fields = nullable.NewNullableWithValue(r.Fields.GetOrEmpty().configuration())
	}
	return result
}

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
