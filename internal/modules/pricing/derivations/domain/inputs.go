package domain

// Configuration replaces the complete derivation for a destination asset.
type Configuration struct {
	SourceAssetCode   string
	Multiplier        string
	Divisor           string
	RoundingIncrement int64
}

// SaveInput identifies one destination in a collection of configuration writes.
type SaveInput struct {
	AssetCode     string
	Configuration Configuration
}
