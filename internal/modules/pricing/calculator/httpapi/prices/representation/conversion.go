package representation

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

type Amounts struct {
	Price     *int64 `json:"price"`
	BuyPrice  *int64 `json:"buy_price"`
	SellPrice *int64 `json:"sell_price"`
	Fee       *int64 `json:"fee"`
}

func AmountsOf(v money.Amounts) Amounts {
	return Amounts{Price: v.Price, BuyPrice: v.BuyPrice, SellPrice: v.SellPrice, Fee: v.Fee}
}

type GroupPriority struct {
	GroupCode string `json:"group_code"`
	Priority  int32  `json:"priority"`
}

func GroupPrioritiesOf(values []settingsdomain.GroupPriority) []GroupPriority {
	result := make([]GroupPriority, len(values))
	for i, v := range values {
		result[i] = GroupPriority{GroupCode: v.GroupCode, Priority: v.Priority}
	}
	return result
}

type Conversion struct {
	SymbolID          int64                 `json:"symbol_id"`
	SymbolCode        string                `json:"symbol_code"`
	AssetCode         string                `json:"asset_code"`
	FromCurrency      symboldomain.Currency `json:"from_currency"`
	ToCurrency        symboldomain.Currency `json:"to_currency"`
	Multiplier        string                `json:"multiplier"`
	Divisor           string                `json:"divisor"`
	ExchangeRateCode  string                `json:"exchange_rate_code"`
	RoundingIncrement int64                 `json:"rounding_increment"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

func ConversionOf(v *conversiondomain.Conversion) *Conversion {
	if v == nil {
		return nil
	}
	return &Conversion{SymbolID: v.SymbolID, SymbolCode: v.SymbolCode, AssetCode: v.AssetCode, FromCurrency: v.FromCurrency, ToCurrency: v.ToCurrency, Multiplier: v.Multiplier, Divisor: v.Divisor, ExchangeRateCode: v.ExchangeRateCode, RoundingIncrement: v.RoundingIncrement, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

type ExchangeRate struct {
	AssetCode  string    `json:"asset_code"`
	Price      int64     `json:"price"`
	ObservedAt time.Time `json:"observed_at"`
}

type ConversionInput struct {
	SymbolCode string                `json:"symbol_code"`
	Currency   symboldomain.Currency `json:"currency"`
	Amounts    Amounts               `json:"amounts"`
}

type ConversionTrace struct {
	Multiplier        string        `json:"multiplier"`
	Divisor           string        `json:"divisor"`
	ExchangeRate      *ExchangeRate `json:"exchange_rate"`
	RoundingIncrement int64         `json:"rounding_increment"`
}

type ConvertedAmounts struct {
	AssetCode string                `json:"asset_code"`
	Currency  symboldomain.Currency `json:"currency"`
	Amounts   Amounts               `json:"amounts"`
	Input     ConversionInput       `json:"input"`
	Trace     ConversionTrace       `json:"trace"`
}

func ConvertedAmountsOf(v *conversiondomain.ConvertedAmounts) *ConvertedAmounts {
	if v == nil {
		return nil
	}
	trace := ConversionTrace{Multiplier: v.Trace.Multiplier, Divisor: v.Trace.Divisor, RoundingIncrement: v.Trace.RoundingIncrement}
	if rate := v.Trace.ExchangeRate; rate != nil {
		trace.ExchangeRate = &ExchangeRate{AssetCode: rate.AssetCode, Price: rate.Price, ObservedAt: rate.ObservedAt}
	}
	return &ConvertedAmounts{AssetCode: v.AssetCode, Currency: v.Currency, Amounts: AmountsOf(v.Amounts), Input: ConversionInput{SymbolCode: v.Input.SymbolCode, Currency: v.Input.Currency, Amounts: AmountsOf(v.Input.Amounts)}, Trace: trace}
}
