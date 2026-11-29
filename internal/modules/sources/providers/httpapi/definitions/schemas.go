package definitions

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

// CreateRequest requires a group and preserves omitted activity for service defaults.
type CreateRequest struct {
	GroupID    int64                   `json:"group_id"`
	Code       string                  `json:"code"`
	Title      string                  `json:"title"`
	IsActive   nullable.Nullable[bool] `json:"is_active"`
	WebsiteURL *string                 `json:"website_url"`
	IconURL    *string                 `json:"icon_url"`
	Color      *string                 `json:"color"`
}

// UpdateRequest preserves field presence and allows group transfer; Code is immutable.
type UpdateRequest struct {
	GroupID    nullable.Nullable[int64]  `json:"group_id"`
	Title      nullable.Nullable[string] `json:"title"`
	IsActive   nullable.Nullable[bool]   `json:"is_active"`
	WebsiteURL nullable.Nullable[string] `json:"website_url"`
	IconURL    nullable.Nullable[string] `json:"icon_url"`
	Color      nullable.Nullable[string] `json:"color"`
}

// ProviderResponse is the public provider definition, separate from its domain record.
type ProviderResponse struct {
	ID         int64     `json:"id"`
	GroupID    int64     `json:"group_id"`
	Code       string    `json:"code"`
	Title      string    `json:"title"`
	IsActive   bool      `json:"is_active"`
	WebsiteURL *string   `json:"website_url"`
	IconURL    *string   `json:"icon_url"`
	Color      *string   `json:"color"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func providerResponse(provider domain.Provider) ProviderResponse {
	return ProviderResponse{
		ID: provider.ID, GroupID: provider.GroupID, Code: provider.Code, Title: provider.Title,
		IsActive: provider.IsActive, WebsiteURL: provider.WebsiteURL, IconURL: provider.IconURL,
		Color: provider.Color, CreatedAt: provider.CreatedAt, UpdatedAt: provider.UpdatedAt,
	}
}

func providerResponses(providers []domain.Provider) []ProviderResponse {
	items := make([]ProviderResponse, len(providers))
	for i, provider := range providers {
		items[i] = providerResponse(provider)
	}
	return items
}
