package domain

import settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"

// Configuration replaces a bubble's reference selection without changing its
// code or catalog metadata. Only explicitly selected symbols and groups take
// part; an empty selection never means every available source.
//
// Reference symbols belong to the asset matching BubbleCode. Each symbol uses
// its existing pricing/conversions settings to reach that asset's unit and
// currency, including its named cached exchange-rate asset when required.
// Group ordering, fallback and aggregation follow the existing pricing policy.
type Configuration struct {
	SymbolCodes     []string
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
}
