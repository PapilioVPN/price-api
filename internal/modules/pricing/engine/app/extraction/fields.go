package extraction

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func (s *selector) extract(d *document) (*domain.FieldResult, error) {
	if s.err != nil {
		return failedField(nil, s.err)
	}
	values, err := s.values(d)
	if err != nil {
		return failedField(nil, err)
	}
	if len(values) > 1 {
		raw, err := json.Marshal(values)
		if err != nil {
			return failedField(nil, err)
		}
		return failedField(raw, &domain.ExtractionError{Kind: domain.FailureAmbiguousValue, Path: s.path})
	}
	var raw json.RawMessage
	if len(values) == 1 {
		raw, err = json.Marshal(values[0])
		if err != nil {
			return failedField(nil, err)
		}
	}
	if len(values) == 0 || values[0] == nil {
		switch s.onMissing {
		case extractordomain.MissingMarketClosed:
			return &domain.FieldResult{Raw: raw, Status: domain.FieldMarketClosed}, nil
		case extractordomain.MissingOmit:
			return &domain.FieldResult{Raw: raw, Status: domain.FieldOmitted}, nil
		default:
			return failedField(raw, &domain.ExtractionError{Kind: domain.FailureMissingPath, Path: s.path})
		}
	}
	value, err := selectedInteger(values[0])
	if err != nil {
		return failedField(raw, &domain.ExtractionError{Kind: domain.FailureInvalidValue, Path: s.path, Cause: err})
	}
	return &domain.FieldResult{Value: &value, Raw: raw, Status: domain.FieldAvailable}, nil
}

// integer preserves the integer part exactly, including values above 2^53.
// Native big.Float parsing rounds toward zero; no float64 or unit scaling is used.
func integer(raw json.RawMessage) (int64, error) {
	text := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
	}
	return integerText(text)
}

// Selected JSON numbers stay exact and selected strings are already decoded.
func selectedInteger(value any) (int64, error) {
	switch value := value.(type) {
	case json.Number:
		return integerText(string(value))
	case string:
		return integerText(value)
	default:
		return 0, strconv.ErrSyntax
	}
}

func integerText(text string) (int64, error) {
	text = normalizeNumber(strings.TrimSpace(text))
	value, err := strconv.ParseInt(text, 10, 64)
	if err == nil {
		return value, nil
	}
	if !strings.ContainsAny(text, ".eE") {
		return 0, err
	}
	number, _, err := big.ParseFloat(text, 10, 64, big.ToZero)
	if err != nil {
		return 0, err
	}
	if number.IsInf() || number.MantExp(nil) > 64 {
		return 0, strconv.ErrRange
	}
	whole, _ := number.Int(nil)
	if !whole.IsInt64() {
		return 0, strconv.ErrRange
	}
	return whole.Int64(), nil
}

var groupedNumber = regexp.MustCompile(`^[+-]?[0-9]{1,3}(?:[,٬٫][0-9]{3})+(?:\.[0-9]+)?$`)

// Source boards use Persian/Arabic digits and grouped numbers. Keep Raw intact;
// normalize only numeric notation, never currency, weight or percentage units.
func normalizeNumber(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		}
		return r
	}, text)
	if groupedNumber.MatchString(text) {
		return strings.Map(func(r rune) rune {
			if r == ',' || r == '٬' || r == '٫' {
				return -1
			}
			return r
		}, text)
	}
	return strings.ReplaceAll(text, "٫", ".")
}

func failedField(raw json.RawMessage, err error) (*domain.FieldResult, error) {
	var extractionError *domain.ExtractionError
	if !errors.As(err, &extractionError) {
		extractionError = &domain.ExtractionError{Kind: domain.FailureInvalidValue, Cause: err}
	}
	return &domain.FieldResult{Raw: raw, Status: domain.FieldError, Error: diagnostic(extractionError)}, extractionError
}

func diagnostic(err *domain.ExtractionError) *domain.Failure {
	return &domain.Failure{Kind: err.Kind, Message: err.Error(), Path: err.Path}
}

// Field-level closure/omission does not discard other available values. Partial
// denotes an extraction error alongside a usable field, not an expected closure.
func status(fields domain.Fields) domain.ExtractorStatus {
	var available, failed, closed int
	for _, field := range []*domain.FieldResult{fields.Price, fields.BuyPrice, fields.SellPrice, fields.Fee} {
		if field == nil {
			continue
		}
		switch field.Status {
		case domain.FieldAvailable:
			available++
		case domain.FieldError:
			failed++
		case domain.FieldMarketClosed:
			closed++
		}
	}
	switch {
	case failed > 0 && available > 0:
		return domain.ExtractorPartial
	case failed > 0:
		return domain.ExtractorError
	case available > 0:
		return domain.ExtractorSuccess
	case closed > 0:
		return domain.ExtractorMarketClosed
	default:
		return domain.ExtractorSuccess
	}
}
