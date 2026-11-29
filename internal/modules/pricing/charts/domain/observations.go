package domain

// Observation is a temporary, exact price sample awaiting candle persistence.
// Asset samples set AssetID; source samples set ProviderID and SymbolID.
// Timestamp is Unix milliseconds. ID identifies this particular observation,
// including its originating run and original observation time.
// Producers prefix IDs with a:<asset_id>: or s:<provider_id>:<symbol_id>: so
// identities are inspectable; Redis indexes series membership separately.
type Observation struct {
	ID         string
	AssetID    int64
	ProviderID int64
	SymbolID   int64
	Timestamp  int64
	Price      int64
}

type AssetKey struct {
	AssetID         int64
	IntervalSeconds int64
	Timestamp       int64
}

type SourceKey struct {
	ProviderID      int64
	SymbolID        int64
	IntervalSeconds int64
	Timestamp       int64
}
