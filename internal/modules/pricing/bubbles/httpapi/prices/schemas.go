package prices

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices/representation"
)

type Response struct {
	RunID        string                `json:"run_id"`
	BubbleCode   string                `json:"bubble_code"`
	CalculatedAt time.Time             `json:"calculated_at"`
	Status       domain.Status         `json:"status"`
	Currency     symboldomain.Currency `json:"currency"`
	Price        *int64                `json:"price"`
	Settings     apiresponse.Settings  `json:"settings"`
	Asset        *view.Result          `json:"asset"`
	Reference    *view.Result          `json:"reference"`
	Error        *PriceFailure         `json:"error"`
}

type PriceFailure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func priceResponse(v domain.Result) Response {
	result := Response{RunID: v.RunID, BubbleCode: v.BubbleCode, CalculatedAt: v.CalculatedAt, Status: v.Status, Currency: v.Currency, Price: v.Price, Settings: apiresponse.SettingsOf(v.Settings)}
	if v.Asset != nil {
		asset := view.ResultOf(*v.Asset)
		result.Asset = &asset
	}
	if v.Reference != nil {
		reference := view.ResultOf(*v.Reference)
		result.Reference = &reference
	}
	if v.Error != nil {
		result.Error = &PriceFailure{Kind: v.Error.Kind, Message: v.Error.Message}
	}
	return result
}
