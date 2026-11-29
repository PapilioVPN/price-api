package extraction

import (
	"errors"
	"time"

	"github.com/antchfx/htmlquery"
	"github.com/antchfx/xmlquery"
	"github.com/antchfx/xpath"
	"github.com/ohler55/ojg/jp"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

type selector struct {
	path      string
	onMissing extractordomain.MissingAction
	err       error
	json      jp.Expr
	filtered  bool
	xml       *xpath.Expr
	html      bool
}

type plan struct {
	version               time.Time
	price, buy, sell, fee *selector
}

func prepare(input domain.ExtractorConfiguration) (*plan, error) {
	result := &plan{version: input.UpdatedAt}
	for _, field := range []struct {
		input  *extractordomain.Field
		target **selector
	}{
		{input.Fields.Price, &result.price}, {input.Fields.BuyPrice, &result.buy},
		{input.Fields.SellPrice, &result.sell}, {input.Fields.Fee, &result.fee},
	} {
		if field.input == nil {
			continue
		}
		compiled, err := prepareSelector(input.Format, *field.input)
		if err != nil {
			compiled = &selector{path: field.input.Path, err: err}
		}
		*field.target = compiled
	}
	if result.price == nil && result.buy == nil && result.sell == nil && result.fee == nil {
		return nil, &domain.ExtractionError{Kind: domain.FailureConfiguration, Cause: errors.New("no quote fields are configured")}
	}
	return result, nil
}

func prepareSelector(format extractordomain.Format, input extractordomain.Field) (*selector, error) {
	result := &selector{path: input.Path, onMissing: input.OnMissing}
	var err error
	switch input.OnMissing {
	case extractordomain.MissingError, extractordomain.MissingMarketClosed, extractordomain.MissingOmit:
	default:
		err = errors.New("unsupported missing-path action")
	}
	if err == nil {
		switch format {
		case extractordomain.FormatJSON:
			result.json, err = jp.ParseString(input.Path)
			for _, fragment := range result.json {
				if _, ok := fragment.(*jp.Filter); ok {
					result.filtered = true
				}
			}
		case extractordomain.FormatXML, extractordomain.FormatHTML:
			result.html = format == extractordomain.FormatHTML
			result.xml, err = xpath.Compile(input.Path)
			if err == nil {
				root := &xmlquery.Node{Type: xmlquery.DocumentNode}
				if _, ok := result.xml.Evaluate(xmlquery.CreateXPathNavigator(root)).(*xpath.NodeIterator); !ok {
					err = errors.New("XPath must select nodes, text or attributes")
				}
			}
		default:
			err = errors.New("unsupported quote document format")
		}
	}
	if err != nil {
		return nil, &domain.ExtractionError{Kind: domain.FailureConfiguration, Path: input.Path, Cause: err}
	}
	return result, nil
}

func (s *selector) values(d *document) ([]any, error) {
	var values []any
	if s.html {
		root, err := d.readHTML()
		if err != nil {
			return nil, &domain.ExtractionError{Kind: domain.FailureInvalidDocument, Path: s.path, Cause: err}
		}
		matches := s.xml.Select(htmlquery.CreateXPathNavigator(root))
		for matches.MoveNext() {
			values = append(values, matches.Current().Value())
		}
	} else if s.xml != nil {
		root, err := d.readXML()
		if err != nil {
			return nil, &domain.ExtractionError{Kind: domain.FailureInvalidDocument, Path: s.path, Cause: err}
		}
		matches := s.xml.Select(xmlquery.CreateXPathNavigator(root))
		for matches.MoveNext() {
			values = append(values, matches.Current().Value())
		}
	} else {
		data, err := d.readJSON()
		if err != nil {
			return nil, &domain.ExtractionError{Kind: domain.FailureInvalidDocument, Path: s.path, Cause: err}
		}
		if s.filtered {
			filter, err := d.readFilterJSON()
			if err != nil {
				return nil, &domain.ExtractionError{Kind: domain.FailureInvalidDocument, Path: s.path, Cause: err}
			}
			for _, location := range s.json.Locate(filter, 0) {
				value, _ := location.FirstFound(data)
				values = append(values, value)
			}
		} else {
			values = s.json.Get(data)
		}
	}
	return values, nil
}
