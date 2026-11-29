package settings

import (
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type SaveRequest struct {
	SymbolCodes     *[]string                  `json:"symbol_codes"`
	Aggregation     settingsdomain.Aggregation `json:"aggregation"`
	GroupPriorities *[]GroupPriorityRequest    `json:"group_priorities"`
}

type GroupPriorityRequest struct {
	GroupCode string `json:"group_code"`
	Priority  *int32 `json:"priority"`
}

func responses(values []domain.Settings) []apiresponse.Settings {
	items := make([]apiresponse.Settings, len(values))
	for i, value := range values {
		items[i] = apiresponse.SettingsOf(value)
	}
	return items
}
