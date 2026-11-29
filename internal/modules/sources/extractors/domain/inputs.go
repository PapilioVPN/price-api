package domain

import "github.com/oapi-codegen/nullable"

// CreateInput requires both parents and an explicit extraction configuration.
// Omitted activity defaults to true in the owning service.
type CreateInput struct {
	FetcherID int64
	SymbolID  int64
	Code      string
	Title     string
	IsActive  nullable.Nullable[bool]
	Format    Format
	Fields    Fields
}

// Profile is the complete mutable state; Code, FetcherID and SymbolID stay stable.
type Profile struct {
	Title    string
	IsActive bool
	Format   Format
	Fields   Fields
}

// Changes preserves omission for partial updates. Supplied Fields replaces all
// mappings, including clearing individual mappings with nil. No field accepts null.
// Services require Format and Fields together when either is changed.
type Changes struct {
	Title    nullable.Nullable[string]
	IsActive nullable.Nullable[bool]
	Format   nullable.Nullable[Format]
	Fields   nullable.Nullable[Fields]
}

// Filter carries storage bounds and optional membership/search/activity filters.
type Filter struct {
	Limit     int
	Offset    int
	FetcherID *int64
	SymbolID  *int64
	Query     *string
	IsActive  *bool
}

// ListInput carries one-based application pages; services convert storage bounds.
type ListInput struct {
	Page      int
	PerPage   int
	FetcherID *int64
	SymbolID  *int64
	Query     *string
	IsActive  *bool
}
