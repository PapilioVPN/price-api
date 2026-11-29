// Package domain defines catalog asset records, inputs, results and errors.
// It performs no I/O; services and storage adapters share these types.
package domain

import "time"

// Asset describes a catalog item independently of its quotes and calculated prices.
type Asset struct {
	ID        int64
	Title     string
	Code      string
	IsActive  bool
	IsHidden  bool
	Color     *string
	IconURL   *string
	Priority  int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Page contains matching assets and their total count before pagination.
type Page struct {
	Items []Asset
	Total int64
}
