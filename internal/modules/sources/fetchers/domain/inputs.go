package domain

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// CreateInput requires a provider, request and interval; omitted activity defaults true.
type CreateInput struct {
	ProviderID   int64
	Code         string
	Title        string
	IsActive     nullable.Nullable[bool]
	Request      httpconfig.Request
	PollInterval time.Duration
}

// Profile is the complete mutable state; Code and ProviderID remain stable.
type Profile struct {
	Title        string
	IsActive     bool
	Request      httpconfig.Request
	PollInterval time.Duration
}

// Changes preserves omitted fields for partial updates. No field accepts null.
// A supplied Request replaces the whole request, including its optional body.
type Changes struct {
	Title        nullable.Nullable[string]
	IsActive     nullable.Nullable[bool]
	Request      nullable.Nullable[httpconfig.Request]
	PollInterval nullable.Nullable[time.Duration]
}

// Filter contains storage bounds and optional provider/search/activity filters.
type Filter struct {
	Limit      int
	Offset     int
	ProviderID *int64
	Query      *string
	IsActive   *bool
}

// ListInput carries application page numbers and optional resource filters.
// Services validate and convert its bounds before storage I/O.
type ListInput struct {
	Page       int
	PerPage    int
	ProviderID *int64
	Query      *string
	IsActive   *bool
}
