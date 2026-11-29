// Package domain defines quote extraction mappings independently of HTTP and pricing.
package domain

import "time"

// Extractor maps one fetcher's response to one symbol. Multiple extractors may
// share a fetcher; reading their fields must not trigger additional HTTP requests.
// Provider identity comes from the fetcher; currency and asset come from the symbol.
type Extractor struct {
	ID        int64
	FetcherID int64
	SymbolID  int64
	Title     string
	Code      string
	IsActive  bool
	Format    Format
	Fields    Fields
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Page contains materialized mappings and their matching total.
type Page struct {
	Items []Extractor
	Total int64
}

// Format selects the response document and its native path syntax.
// JSON fields use JSONPath; XML and HTML fields use XPath.
type Format string

const (
	FormatJSON Format = "json"
	FormatXML  Format = "xml"
	FormatHTML Format = "html"
)

// Fields contains only mappings supplied by this source. A nil mapping means
// the source does not provide that field; it does not imply zero or a fallback.
// Extracting fields does not calculate a replacement price, fees or conversions.
type Fields struct {
	Price     *Field
	BuyPrice  *Field
	SellPrice *Field
	Fee       *Field
}

// Field selects one value from the response using the extractor's Format.
// Missing-path handling applies independently, preserving other extracted fields.
// Invalid documents, ambiguous matches and invalid values are extraction errors,
// rather than missing paths or evidence that the market is closed.
type Field struct {
	Path      string
	OnMissing MissingAction
}

// MissingAction describes what to do when a configured path is absent or null.
// There is no implicit default; a supplied mapping must declare its action.
type MissingAction string

const (
	MissingError        MissingAction = "error"
	MissingMarketClosed MissingAction = "market_closed"
	MissingOmit         MissingAction = "omit"
)
