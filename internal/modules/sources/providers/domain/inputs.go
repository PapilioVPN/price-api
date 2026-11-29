package domain

import "github.com/oapi-codegen/nullable"

// CreateInput requires a group, exact code and title; omitted activity defaults true.
type CreateInput struct {
	GroupID    int64
	Code       string
	Title      string
	IsActive   nullable.Nullable[bool]
	WebsiteURL *string
	IconURL    *string
	Color      *string
}

// Profile is the complete mutable state. Code and CreatedAt remain stable.
type Profile struct {
	GroupID    int64
	Title      string
	IsActive   bool
	WebsiteURL *string
	IconURL    *string
	Color      *string
}

// Changes preserves omission, explicit null and values for partial updates.
// Only WebsiteURL, IconURL and Color may be cleared with null.
type Changes struct {
	GroupID    nullable.Nullable[int64]
	Title      nullable.Nullable[string]
	IsActive   nullable.Nullable[bool]
	WebsiteURL nullable.Nullable[string]
	IconURL    nullable.Nullable[string]
	Color      nullable.Nullable[string]
}

// Filter contains storage bounds and optional group/search/activity filters.
type Filter struct {
	Limit    int
	Offset   int
	GroupID  *int64
	Query    *string
	IsActive *bool
}

// ListInput carries page numbers and optional provider filters.
// Services validate and convert its bounds before storage I/O.
type ListInput struct {
	Page     int
	PerPage  int
	GroupID  *int64
	Query    *string
	IsActive *bool
}
