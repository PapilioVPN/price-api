package httpapi

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

// Field is one configured response path; missing behavior must be explicit.
type Field struct {
	Path      string               `json:"path"`
	OnMissing domain.MissingAction `json:"on_missing"`
}

// Fields keeps absent mappings distinct from configured paths and numeric zero.
type Fields struct {
	Price     *Field `json:"price"`
	BuyPrice  *Field `json:"buy_price"`
	SellPrice *Field `json:"sell_price"`
	Fee       *Field `json:"fee"`
}

type CreateRequest struct {
	FetcherID int64                   `json:"fetcher_id"`
	SymbolID  int64                   `json:"symbol_id"`
	Code      string                  `json:"code"`
	Title     string                  `json:"title"`
	IsActive  nullable.Nullable[bool] `json:"is_active"`
	Format    domain.Format           `json:"format"`
	Fields    Fields                  `json:"fields"`
}

// UpdateRequest preserves presence; changing extraction requires Format and Fields together.
type UpdateRequest struct {
	Title    nullable.Nullable[string]        `json:"title"`
	IsActive nullable.Nullable[bool]          `json:"is_active"`
	Format   nullable.Nullable[domain.Format] `json:"format"`
	Fields   nullable.Nullable[Fields]        `json:"fields"`
}

type ExtractorResponse struct {
	ID        int64         `json:"id"`
	FetcherID int64         `json:"fetcher_id"`
	SymbolID  int64         `json:"symbol_id"`
	Code      string        `json:"code"`
	Title     string        `json:"title"`
	IsActive  bool          `json:"is_active"`
	Format    domain.Format `json:"format"`
	Fields    Fields        `json:"fields"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

func fieldResponse(input *domain.Field) *Field {
	if input == nil {
		return nil
	}
	return &Field{Path: input.Path, OnMissing: input.OnMissing}
}

func extractorResponse(input domain.Extractor) ExtractorResponse {
	return ExtractorResponse{
		ID: input.ID, FetcherID: input.FetcherID, SymbolID: input.SymbolID,
		Code: input.Code, Title: input.Title, IsActive: input.IsActive, Format: input.Format,
		Fields: Fields{Price: fieldResponse(input.Fields.Price), BuyPrice: fieldResponse(input.Fields.BuyPrice),
			SellPrice: fieldResponse(input.Fields.SellPrice), Fee: fieldResponse(input.Fields.Fee)},
		CreatedAt: input.CreatedAt, UpdatedAt: input.UpdatedAt,
	}
}

func extractorResponses(inputs []domain.Extractor) []ExtractorResponse {
	items := make([]ExtractorResponse, len(inputs))
	for i, input := range inputs {
		items[i] = extractorResponse(input)
	}
	return items
}
