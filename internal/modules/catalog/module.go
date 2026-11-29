// Package catalog composes the catalog capability modules.
package catalog

import (
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols"
)

// Module includes catalog modules; each owns its dependencies and registrations.
var Module = fx.Module("catalog",
	assets.Module,
	bubbles.Module,
	symbols.Module,
)
