package domain

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// FetcherConfiguration materializes everything needed to prepare one request and
// interpret its response. Credentials are internal execution data, never task payloads
// or public responses. Only active fetchers, providers and groups participate.
// UpdatedAt identifies the request configuration revision for later preparation.
type FetcherConfiguration struct {
	ID             int64
	Code           string
	ProviderID     int64
	ProviderCode   string
	GroupCode      string
	Request        httpconfig.Request
	UpdatedAt      time.Time
	Credentials    map[string]string
	AutoLogin      *logindomain.AutoLogin
	LoginUpdatedAt *time.Time
	Extractors     []ExtractorConfiguration
}

// ExtractorConfiguration identifies the exact symbol and currency of one mapping.
// Both the mapping and its target symbol are active. UpdatedAt identifies the
// format/path revision; no monetary conversion or missing-value fallback is implied.
type ExtractorConfiguration struct {
	ID         int64
	FetcherID  int64
	Code       string
	SymbolID   int64
	SymbolCode string
	Currency   symboldomain.Currency
	Format     extractordomain.Format
	Fields     extractordomain.Fields
	UpdatedAt  time.Time
}
