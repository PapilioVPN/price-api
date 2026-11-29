// Package pipelines coordinates complete login phases without retaining connections between them.
package pipelines

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	providerservices "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	providerdomain "github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

// Single borrows pool-backed management services and a process-owned prepared executor.
// Use repositories backed by a pool, never a transaction retained across HTTP requests.
type Single struct {
	Configurations services.Single
	Login          *execution.Executor
	Credentials    providerservices.Credentials
}

// Run reads configuration, executes HTTP, then replaces credentials after complete success.
// A persistence failure is returned; successful external requests cannot be rolled back.
func (p Single) Run(ctx context.Context, providerID int64) (providerdomain.Credentials, error) {
	configuration, err := p.configuration(ctx, providerID)
	if err != nil {
		return providerdomain.Credentials{}, err
	}
	return p.execute(ctx, configuration)
}

// RunAutomatic rechecks current opt-in before performing external login work.
func (p Single) RunAutomatic(ctx context.Context, providerID int64) (providerdomain.Credentials, error) {
	configuration, err := p.configuration(ctx, providerID)
	if err != nil {
		return providerdomain.Credentials{}, err
	}
	if !configuration.AutoLogin.Enabled {
		return providerdomain.Credentials{}, domain.ErrAutoLoginDisabled
	}
	return p.execute(ctx, configuration)
}

func (p Single) configuration(ctx context.Context, providerID int64) (domain.Login, error) {
	if p.Login == nil {
		return domain.Login{}, errors.New("login executor is required")
	}
	configuration, err := p.Configurations.GetByProviderID(ctx, providerID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			p.Login.Forget(providerID)
		}
		return domain.Login{}, err
	}
	return configuration, nil
}

func (p Single) execute(ctx context.Context, configuration domain.Login) (providerdomain.Credentials, error) {
	values, err := p.Login.Execute(ctx, configuration)
	if err != nil {
		return providerdomain.Credentials{}, err
	}
	if err := ctx.Err(); err != nil {
		return providerdomain.Credentials{}, err
	}
	return p.Credentials.Set(ctx, configuration.ProviderID, values)
}
