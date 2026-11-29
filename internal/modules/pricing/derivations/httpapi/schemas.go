// Package httpapi exposes asset derivation settings through explicit HTTP contracts.
package httpapi

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type SaveRequest struct {
	SourceAssetCode   string `json:"source_asset_code"`
	Multiplier        string `json:"multiplier"`
	Divisor           string `json:"divisor"`
	RoundingIncrement *int64 `json:"rounding_increment"`
}

type SaveItemRequest struct {
	AssetCode string `json:"asset_code"`
	SaveRequest
}

type SaveManyRequest struct {
	Items *[]SaveItemRequest `json:"items"`
}

type Response struct {
	AssetCode         string    `json:"asset_code"`
	SourceAssetCode   string    `json:"source_asset_code"`
	Multiplier        string    `json:"multiplier"`
	Divisor           string    `json:"divisor"`
	RoundingIncrement int64     `json:"rounding_increment"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func response(value domain.Derivation) Response {
	return Response{AssetCode: value.AssetCode, SourceAssetCode: value.SourceAssetCode,
		Multiplier: value.Multiplier, Divisor: value.Divisor, RoundingIncrement: value.RoundingIncrement,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func responses(values []domain.Derivation) []Response {
	items := make([]Response, len(values))
	for i, value := range values {
		items[i] = response(value)
	}
	return items
}
