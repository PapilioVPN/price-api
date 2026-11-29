package domain

import "github.com/oapi-codegen/nullable"

// Profile is the complete mutable state of an asset; Code remains its stable key.
// Partial updates use Changes instead of reconstructing this complete profile.
type Profile struct {
	Title    string
	IsActive bool
	IsHidden bool
	Color    *string
	IconURL  *string
	Priority int32
}

// Filter contains storage bounds and optional literal search/activity filters.
type Filter struct {
	Limit    int
	Offset   int
	Query    *string
	IsActive *bool
}

// CreateInput retains omitted activity so creation can default to active.
type CreateInput struct {
	Code     string
	Title    string
	IsActive nullable.Nullable[bool]
	IsHidden nullable.Nullable[bool]
	Color    *string
	IconURL  *string
	Priority nullable.Nullable[int32]
}

// Changes distinguishes an omitted field from explicit null and zero values.
// Only Color and IconURL may be cleared with null; Code is immutable.
type Changes struct {
	Title    nullable.Nullable[string]
	IsActive nullable.Nullable[bool]
	IsHidden nullable.Nullable[bool]
	Color    nullable.Nullable[string]
	IconURL  nullable.Nullable[string]
	Priority nullable.Nullable[int32]
}

// ListInput carries application page numbers and optional resource filters.
// Services convert Page and PerPage to the repository's Filter bounds.
type ListInput struct {
	Page     int
	PerPage  int
	Query    *string
	IsActive *bool
}
