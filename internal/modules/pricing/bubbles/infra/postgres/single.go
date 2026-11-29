package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

//go:embed queries/save.sql
var saveSQL string

//go:embed queries/get_by_code.sql
var getByCodeSQL string

//go:embed queries/delete.sql
var deleteSQL string

// Save replaces the complete reference selection in one query. Supplied
// timestamps are ignored; creation time is preserved and nil lists are cleared.
func (r Repository) Save(ctx context.Context, value domain.Settings) (domain.Settings, error) {
	return scanSettings(r.DB.QueryRow(ctx, saveSQL, value.BubbleCode, value.SymbolCodes,
		value.Aggregation, value.GroupPriorities))
}

// GetByCode uses the exact bubble code and returns nil when settings are absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Settings, error) {
	return optionalSettings(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Delete removes only the reference settings and returns nil when absent.
func (r Repository) Delete(ctx context.Context, code string) (*domain.Settings, error) {
	return optionalSettings(r.DB.QueryRow(ctx, deleteSQL, code))
}
