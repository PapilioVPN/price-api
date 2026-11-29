// Package domain defines quote providers independently of fetching and pricing.
package domain

import "time"

// Provider identifies a source of quotes and belongs to one configurable group.
// Multiple fetchers may read the same provider; they do not create extra providers.
type Provider struct {
	ID         int64
	GroupID    int64
	Title      string
	Code       string
	IsActive   bool
	WebsiteURL *string
	IconURL    *string
	Color      *string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Page contains a materialized provider page and its matching total.
type Page struct {
	Items []Provider
	Total int64
}
