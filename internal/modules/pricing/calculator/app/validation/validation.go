// Package validation checks execution requests before queue submission.
package validation

import "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"

// ID checks one positive execution identity.
func ID(id int64) error {
	if id <= 0 {
		return domain.ErrInvalidInput
	}
	return nil
}

// IDs checks the requested bound before deduplication and validates every identity.
func IDs(ids []int64, maxSize int) error {
	if len(ids) == 0 || len(ids) > maxSize {
		return domain.ErrInvalidInput
	}
	for _, id := range ids {
		if err := ID(id); err != nil {
			return err
		}
	}
	return nil
}
