// Package services manages bubble reference settings independently of valuation.
package services

import (
	"context"
	"errors"

	assetdomain "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	bubbledomain "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	groupdomain "github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

type SingleRepository interface {
	Save(context.Context, domain.Settings) (domain.Settings, error)
	GetByCode(context.Context, string) (*domain.Settings, error)
	Delete(context.Context, string) (*domain.Settings, error)
}

type BubbleLookup interface {
	GetByCode(context.Context, string) (*bubbledomain.Bubble, error)
}

type AssetLookup interface {
	GetByCode(context.Context, string) (*assetdomain.Asset, error)
}

type SymbolLookup interface {
	GetByCodes(context.Context, []string) ([]symboldomain.Symbol, error)
}

type GroupLookup interface {
	GetByCodes(context.Context, []string) ([]groupdomain.Group, error)
}

type Single struct {
	Repository SingleRepository
	Bubbles    BubbleLookup
	Assets     AssetLookup
	Symbols    SymbolLookup
	Groups     GroupLookup
}

// Save validates the complete selection before writing. Lookups include inactive
// definitions and use one native set read per selected symbol/group collection.
// Conversion readiness and current quote availability belong to valuation.
func (s Single) Save(ctx context.Context, code string, input domain.Configuration) (domain.Settings, error) {
	if err := validation.Code("bubble_code", code); err != nil {
		return domain.Settings{}, err
	}
	if err := validation.Configuration(input); err != nil {
		return domain.Settings{}, err
	}
	bubble, err := s.Bubbles.GetByCode(ctx, code)
	if err != nil {
		return domain.Settings{}, err
	}
	if bubble == nil {
		return domain.Settings{}, domain.ErrBubbleNotFound
	}
	if len(input.SymbolCodes) > 0 {
		asset, err := s.Assets.GetByCode(ctx, code)
		if err != nil {
			return domain.Settings{}, err
		}
		if asset == nil {
			return domain.Settings{}, domain.ErrAssetNotFound
		}
		symbols, err := s.Symbols.GetByCodes(ctx, input.SymbolCodes)
		if err != nil {
			return domain.Settings{}, err
		}
		if len(symbols) != len(input.SymbolCodes) {
			return domain.Settings{}, domain.ErrSymbolNotFound
		}
		for _, symbol := range symbols {
			if symbol.AssetID != asset.ID {
				return domain.Settings{}, &domain.ValidationError{Field: "symbol_codes", Cause: errors.New("reference symbols must belong to the matching asset")}
			}
		}
	}
	if len(input.GroupPriorities) > 0 {
		codes := make([]string, len(input.GroupPriorities))
		for i, group := range input.GroupPriorities {
			codes[i] = group.GroupCode
		}
		groups, err := s.Groups.GetByCodes(ctx, codes)
		if err != nil {
			return domain.Settings{}, err
		}
		if len(groups) != len(codes) {
			return domain.Settings{}, domain.ErrGroupNotFound
		}
	}
	return s.Repository.Save(ctx, domain.Settings{BubbleCode: code, SymbolCodes: input.SymbolCodes,
		Aggregation: input.Aggregation, GroupPriorities: input.GroupPriorities})
}

// GetByCode reads saved settings even if their matching catalog records were removed.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Settings, error) {
	if err := validation.Code("bubble_code", code); err != nil {
		return domain.Settings{}, err
	}
	return require(s.Repository.GetByCode(ctx, code))
}

// Delete removes settings only, without catalog lookups or dependent mutations.
func (s Single) Delete(ctx context.Context, code string) (domain.Settings, error) {
	if err := validation.Code("bubble_code", code); err != nil {
		return domain.Settings{}, err
	}
	return require(s.Repository.Delete(ctx, code))
}

func require(value *domain.Settings, err error) (domain.Settings, error) {
	if err != nil {
		return domain.Settings{}, err
	}
	if value == nil {
		return domain.Settings{}, domain.ErrNotFound
	}
	return *value, nil
}
