package settings

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func (r SaveRequest) configuration(maxSize int) (domain.Configuration, error) {
	if r.SymbolCodes == nil {
		return domain.Configuration{}, required("symbol_codes")
	}
	if r.GroupPriorities == nil {
		return domain.Configuration{}, required("group_priorities")
	}
	if len(*r.SymbolCodes) > maxSize {
		return domain.Configuration{}, &domain.ValidationError{Field: "symbol_codes", Cause: errors.New("selection exceeds the configured maximum")}
	}
	if len(*r.GroupPriorities) > maxSize {
		return domain.Configuration{}, &domain.ValidationError{Field: "group_priorities", Cause: errors.New("selection exceeds the configured maximum")}
	}
	groups := make([]settingsdomain.GroupPriority, len(*r.GroupPriorities))
	for i, group := range *r.GroupPriorities {
		if group.Priority == nil {
			return domain.Configuration{}, required(fmt.Sprintf("group_priorities[%d].priority", i))
		}
		groups[i] = settingsdomain.GroupPriority{GroupCode: group.GroupCode, Priority: *group.Priority}
	}
	return domain.Configuration{SymbolCodes: *r.SymbolCodes, Aggregation: r.Aggregation, GroupPriorities: groups}, nil
}

func required(field string) error {
	return &domain.ValidationError{Field: field, Cause: errors.New("an explicit non-null value is required")}
}

func readCode(w http.ResponseWriter, r *http.Request) (string, bool) {
	code := chi.URLParam(r, "bubble_code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid bubble code")
			return "", false
		}
	}
	return code, true
}
