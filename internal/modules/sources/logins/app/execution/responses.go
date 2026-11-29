package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"reflect"
	"slices"

	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
	"golang.org/x/net/http/httpguts"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type selector struct {
	source domain.ValueSource
	path   string
	json   jp.Expr
	xml    *xpath.Expr
}

type check struct {
	selector selector
	operator domain.Comparison
	expected any
}

type condition struct {
	statuses []int
	checks   []check
}

// Each materialized response is parsed at most once per requested format.
type response struct {
	domain.Response
	jsonRead bool
	json     any
	jsonErr  error
	xmlRead  bool
	xml      *xmlquery.Node
	xmlErr   error
}

func prepareSelector(input domain.Selector) (selector, error) {
	result := selector{source: input.Source, path: input.Path}
	var err error
	switch input.Source {
	case domain.ValueJSONPath:
		result.json, err = jp.ParseString(input.Path)
	case domain.ValueXPath:
		result.xml, err = xpath.Compile(input.Path)
	case domain.ValueHeader, domain.ValueCookie:
		if !httpguts.ValidHeaderFieldName(input.Path) {
			err = errors.New("invalid response field name")
		}
	default:
		err = errors.New("unsupported response selector")
	}
	return result, err
}

func prepareCondition(input domain.ResponseCondition) (condition, error) {
	if len(input.StatusCodes) == 0 && len(input.Checks) == 0 {
		return condition{}, errors.New("empty response condition")
	}
	result := condition{statuses: slices.Clone(input.StatusCodes)}
	for _, input := range input.Checks {
		selected, err := prepareSelector(input.Selector)
		if err != nil {
			return condition{}, err
		}
		item := check{selector: selected, operator: input.Operator}
		switch input.Operator {
		case domain.CompareEqual, domain.CompareNotEqual:
			item.expected, err = oj.Parse(input.Value)
			if err != nil {
				return condition{}, err
			}
		case domain.ComparePresent, domain.CompareAbsentOrNull:
		default:
			return condition{}, errors.New("unsupported response comparison")
		}
		result.checks = append(result.checks, item)
	}
	return result, nil
}

func (s selector) read(r *response) (any, bool, error) {
	var values []any
	switch s.source {
	case domain.ValueJSONPath:
		if !r.jsonRead {
			r.json, r.jsonErr = oj.Parse(r.Body)
			r.jsonRead = true
		}
		if r.jsonErr != nil {
			return nil, false, r.jsonErr
		}
		values = s.json.Get(r.json)
	case domain.ValueXPath:
		if !r.xmlRead {
			r.xml, r.xmlErr = xmlquery.Parse(bytes.NewReader(r.Body))
			r.xmlRead = true
		}
		if r.xmlErr != nil {
			return nil, false, r.xmlErr
		}
		for _, node := range xmlquery.QuerySelectorAll(r.xml, s.xml) {
			values = append(values, node.InnerText())
		}
	case domain.ValueHeader:
		for _, value := range r.Headers.Values(s.path) {
			values = append(values, value)
		}
	case domain.ValueCookie:
		for _, cookie := range (&http.Response{Header: r.Headers}).Cookies() {
			if cookie.Name == s.path {
				values = append(values, cookie.Value)
			}
		}
	}
	if len(values) > 1 {
		return nil, false, errors.New("response selector matched multiple values")
	}
	if len(values) == 0 {
		return nil, false, nil
	}
	return values[0], true, nil
}

func (c condition) matches(r *response) (bool, error) {
	if len(c.statuses) != 0 && !slices.Contains(c.statuses, r.StatusCode) {
		return false, nil
	}
	for _, check := range c.checks {
		value, present, err := check.selector.read(r)
		if err != nil {
			return false, err
		}
		var matched bool
		switch check.operator {
		case domain.ComparePresent:
			matched = present
		case domain.CompareAbsentOrNull:
			matched = !present || value == nil
		case domain.CompareEqual:
			matched = present && equal(value, check.expected)
		case domain.CompareNotEqual:
			matched = present && !equal(value, check.expected)
		}
		if !matched {
			return false, nil
		}
	}
	return true, nil
}

// JSON numbers keep numeric equality without converting large integer identifiers to float64.
func equal(left, right any) bool {
	switch left.(type) {
	case int64, float64, json.Number:
		switch right.(type) {
		case int64, float64, json.Number:
			a, okA := new(big.Rat).SetString(fmt.Sprint(left))
			b, okB := new(big.Rat).SetString(fmt.Sprint(right))
			return okA && okB && a.Cmp(b) == 0
		}
	}
	return reflect.DeepEqual(left, right)
}
