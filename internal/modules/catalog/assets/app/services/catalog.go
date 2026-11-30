package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

type CatalogRepository interface {
	GetAll(context.Context, *bool, *bool) ([]domain.CatalogEntry, error)
	GetCatalogCodes(context.Context, *bool, *bool) ([]string, error)
	CatalogExists(context.Context, string, *bool, *bool) (bool, error)
}

// Catalog owns public visibility; repositories only apply explicit filters.
type Catalog struct{ Repository CatalogRepository }

func (q Catalog) All(ctx context.Context) ([]domain.CatalogEntry, error) {
	active, hidden := true, false
	return q.Repository.GetAll(ctx, &active, &hidden)
}

func (q Catalog) Codes(ctx context.Context) ([]string, error) {
	active, hidden := true, false
	return q.Repository.GetCatalogCodes(ctx, &active, &hidden)
}

func (q Catalog) Exists(ctx context.Context, code string) (bool, error) {
	active, hidden := true, false
	return q.Repository.CatalogExists(ctx, code, &active, &hidden)
}
