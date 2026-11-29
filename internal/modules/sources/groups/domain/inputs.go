package domain

import "github.com/oapi-codegen/nullable"

// Profile is the complete mutable state. Code remains the group's stable identity.
type Profile struct {
	Title    string
	IsActive bool
}

// CreateInput preserves omitted activity for the creation default.
type CreateInput struct {
	Code     string
	Title    string
	IsActive nullable.Nullable[bool]
}

// Changes preserves omitted and explicit values. Neither field accepts null.
type Changes struct {
	Title    nullable.Nullable[string]
	IsActive nullable.Nullable[bool]
}

// Filter contains storage bounds and optional literal search and activity filters.
type Filter struct {
	Limit    int
	Offset   int
	Query    *string
	IsActive *bool
}

// ListInput carries application page numbers and optional resource filters.
// Services convert Page and PerPage to the repository's Filter bounds.
type ListInput struct {
	Page     int
	PerPage  int
	Query    *string
	IsActive *bool
}
