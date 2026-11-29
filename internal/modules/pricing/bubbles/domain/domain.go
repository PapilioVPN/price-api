// Package domain declares bubble settings and valuation results independently of catalog display records.
package domain

import (
	"time"

	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// Settings selects the reference price used to value one bubble. BubbleCode
// matches the independent catalog bubble and its asset by their exact code.
// It does not establish a foreign key or couple their deletion behavior.
type Settings struct {
	BubbleCode      string
	SymbolCodes     []string
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ExecutionConfiguration contains only current, eligible reference inputs.
// It does not require domestic asset pricing settings or an enabled schedule.
type ExecutionConfiguration struct {
	Settings  Settings
	Reference calculatordomain.Configuration
}
