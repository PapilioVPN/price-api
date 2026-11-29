// Package domain defines fetcher configuration independently of execution and extraction.
package domain

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Fetcher describes one independent request owned by a quote provider.
// Extractors reference its ID and interpret the same response for their target symbols.
// Request URL, header/query values and body may reference the provider's named
// credentials through text/template's .Credentials map. Cookies use the Cookie
// header. Use the shared path/query/json helpers for the destination's encoding.
// Credential values stay with the provider; this record stores request templates.
type Fetcher struct {
	ID           int64
	ProviderID   int64
	Title        string
	Code         string
	IsActive     bool
	Request      httpconfig.Request
	PollInterval time.Duration // Stored metadata; central engine cadence comes from pricing settings.
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Page contains a materialized fetcher page and its matching total.
type Page struct {
	Items []Fetcher
	Total int64
}
