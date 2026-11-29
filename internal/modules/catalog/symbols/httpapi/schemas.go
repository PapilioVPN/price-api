package httpapi

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

// CreateRequest requires an asset and quote currency, preserving optional defaults.
type CreateRequest struct {
	AssetID     int64                    `json:"asset_id"`
	Code        string                   `json:"code"`
	Title       string                   `json:"title"`
	Currency    domain.Currency          `json:"currency"`
	IsActive    nullable.Nullable[bool]  `json:"is_active"`
	Description *string                  `json:"description"`
	Color       *string                  `json:"color"`
	IconURL     *string                  `json:"icon_url"`
	Priority    nullable.Nullable[int32] `json:"priority"`
}

// UpdateRequest preserves field presence; Code and AssetID are not mutable.
type UpdateRequest struct {
	Title       nullable.Nullable[string]          `json:"title"`
	Currency    nullable.Nullable[domain.Currency] `json:"currency"`
	IsActive    nullable.Nullable[bool]            `json:"is_active"`
	Description nullable.Nullable[string]          `json:"description"`
	Color       nullable.Nullable[string]          `json:"color"`
	IconURL     nullable.Nullable[string]          `json:"icon_url"`
	Priority    nullable.Nullable[int32]           `json:"priority"`
}

// SymbolResponse is the wire representation, independently of domain field tags.
type SymbolResponse struct {
	ID          int64           `json:"id"`
	AssetID     int64           `json:"asset_id"`
	Title       string          `json:"title"`
	Code        string          `json:"code"`
	Currency    domain.Currency `json:"currency"`
	IsActive    bool            `json:"is_active"`
	Description *string         `json:"description"`
	Color       *string         `json:"color"`
	IconURL     *string         `json:"icon_url"`
	Priority    int32           `json:"priority"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

func symbolResponse(symbol domain.Symbol) SymbolResponse {
	return SymbolResponse{
		ID: symbol.ID, AssetID: symbol.AssetID, Title: symbol.Title, Code: symbol.Code,
		Currency: symbol.Currency, IsActive: symbol.IsActive, Description: symbol.Description,
		Color: symbol.Color, IconURL: symbol.IconURL, Priority: symbol.Priority,
		CreatedAt: symbol.CreatedAt, UpdatedAt: symbol.UpdatedAt,
	}
}

func symbolResponses(symbols []domain.Symbol) []SymbolResponse {
	items := make([]SymbolResponse, len(symbols))
	for i, symbol := range symbols {
		items[i] = symbolResponse(symbol)
	}
	return items
}
