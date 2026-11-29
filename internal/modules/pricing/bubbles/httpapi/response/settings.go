package response

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type Settings struct {
	BubbleCode      string                     `json:"bubble_code"`
	SymbolCodes     []string                   `json:"symbol_codes"`
	Aggregation     settingsdomain.Aggregation `json:"aggregation"`
	GroupPriorities []GroupPriority            `json:"group_priorities"`
	CreatedAt       time.Time                  `json:"created_at"`
	UpdatedAt       time.Time                  `json:"updated_at"`
}

type GroupPriority struct {
	GroupCode string `json:"group_code"`
	Priority  int32  `json:"priority"`
}

func SettingsOf(value domain.Settings) Settings {
	symbols := value.SymbolCodes
	if symbols == nil {
		symbols = []string{}
	}
	groups := make([]GroupPriority, len(value.GroupPriorities))
	for i, group := range value.GroupPriorities {
		groups[i] = GroupPriority{GroupCode: group.GroupCode, Priority: group.Priority}
	}
	return Settings{BubbleCode: value.BubbleCode, SymbolCodes: symbols, Aggregation: value.Aggregation,
		GroupPriorities: groups, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}
