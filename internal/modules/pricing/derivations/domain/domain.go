// Package domain declares asset-to-asset pricing configuration without I/O.
package domain

import "time"

// Derivation scales the cached price of SourceAssetCode to price AssetCode.
// Factors are exact numeric strings. RoundingIncrement is expressed in the
// destination asset's smallest monetary unit.
type Derivation struct {
	AssetCode         string
	SourceAssetCode   string
	Multiplier        string
	Divisor           string
	RoundingIncrement int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ExecutionConfiguration pairs a definition with its materialized destination
// identity. Reading catalog activity and configuration belongs to the pipeline.
type ExecutionConfiguration struct {
	AssetID       int64
	Configuration Derivation
}

// Run identifies accepted derivation work, not a completed price.
type Run struct {
	ID    string
	Queue string
}
