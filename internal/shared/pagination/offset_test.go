package pagination_test

import (
	"errors"
	"math"
	"testing"

	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

func TestOffset(t *testing.T) {
	for _, test := range []struct {
		page, perPage, offset int
		err                   error
	}{
		{1, 25, 0, nil}, {2, 25, 25, nil}, {5, 20, 80, nil},
		{math.MaxInt, 1, math.MaxInt - 1, nil}, {2, math.MaxInt, math.MaxInt, nil},
		{0, 25, 0, pagination.ErrPage}, {-1, 25, 0, pagination.ErrPage},
		{1, 0, 0, pagination.ErrPerPage}, {1, -1, 0, pagination.ErrPerPage},
		{math.MaxInt, 2, 0, pagination.ErrPage}, {3, math.MaxInt, 0, pagination.ErrPage},
	} {
		offset, err := pagination.Offset(test.page, test.perPage)
		if offset != test.offset || !errors.Is(err, test.err) {
			t.Fatalf("page=%d per_page=%d: offset=%d error=%v", test.page, test.perPage, offset, err)
		}
	}
}
