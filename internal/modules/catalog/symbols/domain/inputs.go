package domain

import "github.com/oapi-codegen/nullable"

// CreateInput requires the asset and currency; omission defaults activity and priority.
type CreateInput struct {
	AssetID     int64
	Code        string
	Title       string
	Currency    Currency
	IsActive    nullable.Nullable[bool]
	Description *string
	Color       *string
	IconURL     *string
	Priority    nullable.Nullable[int32]
}

// Profile contains the complete mutable state; Code and AssetID remain stable.
type Profile struct {
	Title       string
	Currency    Currency
	IsActive    bool
	Description *string
	Color       *string
	IconURL     *string
	Priority    int32
}

// Changes preserves omitted fields and explicit nulls for partial updates.
// Only Description, Color and IconURL may be cleared with null.
type Changes struct {
	Title       nullable.Nullable[string]
	Currency    nullable.Nullable[Currency]
	IsActive    nullable.Nullable[bool]
	Description nullable.Nullable[string]
	Color       nullable.Nullable[string]
	IconURL     nullable.Nullable[string]
	Priority    nullable.Nullable[int32]
}

// Filter contains storage bounds and optional membership/search/activity filters.
type Filter struct {
	Limit    int
	Offset   int
	AssetID  *int64
	Query    *string
	IsActive *bool
}

// ListInput carries application page numbers and optional resource filters.
// Services convert Page and PerPage to the repository's Filter bounds.
type ListInput struct {
	Page     int
	PerPage  int
	AssetID  *int64
	Query    *string
	IsActive *bool
}
