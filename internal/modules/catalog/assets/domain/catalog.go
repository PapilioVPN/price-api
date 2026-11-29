package domain

// CatalogEntry is the display projection, independent of management fields.
type CatalogEntry struct {
	Title, Code    string
	Color, IconURL *string
}
