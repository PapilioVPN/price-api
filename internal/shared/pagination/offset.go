// Package pagination converts application page numbers to safe storage offsets.
package pagination

import (
	"errors"
	"math"
)

var (
	ErrPage    = errors.New("page must be positive and its offset must fit in an integer")
	ErrPerPage = errors.New("per_page must be positive")
)

// Offset converts a one-based page number without overflowing the storage offset.
func Offset(page, perPage int) (int, error) {
	if page < 1 {
		return 0, ErrPage
	}
	if perPage < 1 {
		return 0, ErrPerPage
	}
	if page-1 > math.MaxInt/perPage {
		return 0, ErrPage
	}
	return (page - 1) * perPage, nil
}
