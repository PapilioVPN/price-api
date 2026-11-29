package httpapi

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

// CreateRequest preserves optional creation defaults independently of storage records.
type CreateRequest struct {
	Code     string                   `json:"code"`
	Title    string                   `json:"title"`
	IsActive nullable.Nullable[bool]  `json:"is_active"`
	IsHidden nullable.Nullable[bool]  `json:"is_hidden"`
	Color    *string                  `json:"color"`
	IconURL  *string                  `json:"icon_url"`
	Priority nullable.Nullable[int32] `json:"priority"`
}

// UpdateRequest retains omitted, null and zero values. Code is not mutable.
type UpdateRequest struct {
	Title    nullable.Nullable[string] `json:"title"`
	IsActive nullable.Nullable[bool]   `json:"is_active"`
	IsHidden nullable.Nullable[bool]   `json:"is_hidden"`
	Color    nullable.Nullable[string] `json:"color"`
	IconURL  nullable.Nullable[string] `json:"icon_url"`
	Priority nullable.Nullable[int32]  `json:"priority"`
}

// AssetResponse is the management representation, independent of domain field tags.
type AssetResponse struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Code      string    `json:"code"`
	IsActive  bool      `json:"is_active"`
	IsHidden  bool      `json:"is_hidden"`
	Color     *string   `json:"color"`
	IconURL   *string   `json:"icon_url"`
	Priority  int32     `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func assetResponse(asset domain.Asset) AssetResponse {
	return AssetResponse{
		ID: asset.ID, Title: asset.Title, Code: asset.Code, IsActive: asset.IsActive, IsHidden: asset.IsHidden,
		Color: asset.Color, IconURL: asset.IconURL, Priority: asset.Priority,
		CreatedAt: asset.CreatedAt, UpdatedAt: asset.UpdatedAt,
	}
}

func assetResponses(assets []domain.Asset) []AssetResponse {
	items := make([]AssetResponse, len(assets))
	for i, asset := range assets {
		items[i] = assetResponse(asset)
	}
	return items
}
