// Package domain defines catalog symbols independently of source quotes and pricing.
package domain

import "time"

// Currency identifies the currency of a quote, whose amounts use its smallest unit.
type Currency string

const (
	CurrencyRial Currency = "rial"
	CurrencyUSD  Currency = "usd"
)

// Symbol identifies an instrument quoted by sources and belongs to exactly one asset.
// Several symbols may describe different units or settlement terms for the same asset.
// Code is a configurable identity; pricing owns conversion and input selection.
type Symbol struct {
	ID          int64
	AssetID     int64
	Title       string
	Code        string
	Currency    Currency
	IsActive    bool
	Description *string
	Color       *string
	IconURL     *string
	Priority    int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Page contains matching symbols and their count before pagination.
type Page struct {
	Items []Symbol
	Total int64
}
