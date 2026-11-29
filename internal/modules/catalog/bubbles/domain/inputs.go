package domain

import "github.com/oapi-codegen/nullable"

// Profile is the complete mutable state of a bubble definition.
// Code is its stable matching key and is supplied separately on creation.
type Profile struct {
	Title    string
	IsActive bool
	Color    *string
	IconURL  *string
	Priority int32
}

// Filter contains trusted page bounds and optional literal search/activity filters.
type Filter struct {
	Limit    int
	Offset   int
	Query    *string
	IsActive *bool
}

// CreateInput preserves omitted activity and priority for creation defaults.
type CreateInput struct {
	Code     string
	Title    string
	IsActive nullable.Nullable[bool]
	Color    *string
	IconURL  *string
	Priority nullable.Nullable[int32]
}

// Changes preserves omission, null and explicit values. Code is immutable.
// Only Color and IconURL may be cleared with null.
type Changes struct {
	Title    nullable.Nullable[string]
	IsActive nullable.Nullable[bool]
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
