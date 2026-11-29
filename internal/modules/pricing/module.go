// Package pricing composes pricing capability modules.
package pricing

import (
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings"
)

var Module = fx.Module("pricing", settings.Module, charts.Module, conversions.Module, derivations.Module, engine.Module, calculator.Module, bubbles.Module)
