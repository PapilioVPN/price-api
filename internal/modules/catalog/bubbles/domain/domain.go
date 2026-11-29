// Package domain defines catalog bubble records independently of pricing.
package domain

import "time"

// Bubble describes the display and activity settings of an asset's price bubble.
// Code is used to match an asset when present; definitions remain independent.
// Pricing owns the calculated values.
type Bubble struct {
	ID        int64
	Title     string
	Code      string
	IsActive  bool
	Color     *string
	IconURL   *string
	Priority  int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Page contains matching bubble definitions and their total before pagination.
type Page struct {
	Items []Bubble
	Total int64
}
