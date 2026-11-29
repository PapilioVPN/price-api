package representation

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type DerivationConfiguration struct {
	AssetCode         string    `json:"asset_code"`
	SourceAssetCode   string    `json:"source_asset_code"`
	Multiplier        string    `json:"multiplier"`
	Divisor           string    `json:"divisor"`
	RoundingIncrement int64     `json:"rounding_increment"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type DerivationTrace struct {
	Configuration DerivationConfiguration `json:"configuration"`
	Source        *Result                 `json:"source"`
}

func DerivationTraceOf(value *domain.DerivationTrace) *DerivationTrace {
	if value == nil {
		return nil
	}
	p := value.Configuration
	trace := &DerivationTrace{Configuration: DerivationConfiguration{AssetCode: p.AssetCode, SourceAssetCode: p.SourceAssetCode,
		Multiplier: p.Multiplier, Divisor: p.Divisor, RoundingIncrement: p.RoundingIncrement, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}}
	if value.Source != nil {
		source := ResultOf(*value.Source)
		trace.Source = &source
	}
	return trace
}
