package httpapi

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
)

// CreateRequest preserves optional defaults separately from the stored definition.
type CreateRequest struct {
	Code     string                   `json:"code"`
	Title    string                   `json:"title"`
	IsActive nullable.Nullable[bool]  `json:"is_active"`
	Color    *string                  `json:"color"`
	IconURL  *string                  `json:"icon_url"`
	Priority nullable.Nullable[int32] `json:"priority"`
}

// UpdateRequest retains omitted, null and zero values; Code is immutable.
type UpdateRequest struct {
	Title    nullable.Nullable[string] `json:"title"`
	IsActive nullable.Nullable[bool]   `json:"is_active"`
	Color    nullable.Nullable[string] `json:"color"`
	IconURL  nullable.Nullable[string] `json:"icon_url"`
	Priority nullable.Nullable[int32]  `json:"priority"`
}

// BubbleResponse is the public definition, independently of domain serialization.
type BubbleResponse struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Code      string    `json:"code"`
	IsActive  bool      `json:"is_active"`
	Color     *string   `json:"color"`
	IconURL   *string   `json:"icon_url"`
	Priority  int32     `json:"priority"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func bubbleResponse(bubble domain.Bubble) BubbleResponse {
	return BubbleResponse{
		ID: bubble.ID, Title: bubble.Title, Code: bubble.Code, IsActive: bubble.IsActive,
		Color: bubble.Color, IconURL: bubble.IconURL, Priority: bubble.Priority,
		CreatedAt: bubble.CreatedAt, UpdatedAt: bubble.UpdatedAt,
	}
}

func bubbleResponses(bubbles []domain.Bubble) []BubbleResponse {
	items := make([]BubbleResponse, len(bubbles))
	for i, bubble := range bubbles {
		items[i] = bubbleResponse(bubble)
	}
	return items
}
