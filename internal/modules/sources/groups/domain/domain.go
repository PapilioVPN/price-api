// Package domain defines configurable source groups independently of pricing policy.
package domain

import "time"

// Group classifies sources. Pricing settings own each asset's group order.
type Group struct {
	ID        int64
	Title     string
	Code      string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Page contains matching groups and their total before pagination.
type Page struct {
	Items []Group
	Total int64
}
