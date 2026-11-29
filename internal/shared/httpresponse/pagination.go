package httpresponse

import "net/http"

// PagerMeta is Core's pagination contract; request page/per_page stay inputs.
type PagerMeta struct {
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
	HasPrev    bool  `json:"has_prev"`
	HasNext    bool  `json:"has_next"`
}

func Page[T any](w http.ResponseWriter, items []T, page, perPage int, total int64) {
	pages := total / int64(perPage)
	if total%int64(perPage) != 0 {
		pages++
	}
	WithMeta(w, items, PagerMeta{TotalItems: total, TotalPages: pages, HasPrev: page > 1, HasNext: int64(page) < pages})
}
