// Package system composes dependency health and background task observation.
package system

import (
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/system/health"
	"github.com/PapilioVPN/price-api/internal/modules/system/jobs"
)

// Module includes system modules; each owns its dependencies and registrations.
var Module = fx.Module("system",
	health.Module,
	jobs.Module,
)
