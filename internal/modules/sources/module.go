// Package sources composes source configuration and ingestion capabilities.
package sources

import (
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers"
)

// Module includes modules that own their dependencies and registrations.
var Module = fx.Module("sources", groups.Module, providers.Module, logins.Module, fetchers.Module, extractors.Module)
