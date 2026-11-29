package httpapi

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

// CreateRequest distinguishes omitted activity from explicit false or null.
type CreateRequest struct {
	Code     string                  `json:"code"`
	Title    string                  `json:"title"`
	IsActive nullable.Nullable[bool] `json:"is_active"`
}

// UpdateRequest exposes only mutable fields and preserves their presence.
type UpdateRequest struct {
	Title    nullable.Nullable[string] `json:"title"`
	IsActive nullable.Nullable[bool]   `json:"is_active"`
}

// GroupResponse is the public source group definition.
type GroupResponse struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Code      string    `json:"code"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func groupResponse(group domain.Group) GroupResponse {
	return GroupResponse{
		ID: group.ID, Title: group.Title, Code: group.Code, IsActive: group.IsActive,
		CreatedAt: group.CreatedAt, UpdatedAt: group.UpdatedAt,
	}
}

func groupResponses(groups []domain.Group) []GroupResponse {
	items := make([]GroupResponse, len(groups))
	for i, group := range groups {
		items[i] = groupResponse(group)
	}
	return items
}
