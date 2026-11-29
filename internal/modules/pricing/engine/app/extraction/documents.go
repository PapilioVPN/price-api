package extraction

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/antchfx/htmlquery"
	"github.com/antchfx/xmlquery"
	"github.com/ohler55/ojg/oj"
	"golang.org/x/net/html"
)

// Each response has its own document state. Exact JSON numbers are authoritative;
// the SDK's numeric filter view is built only for paths that actually use filters.
type document struct {
	body                          []byte
	jsonRead, filterRead, xmlRead bool
	json, filter                  any
	xml                           *xmlquery.Node
	jsonErr, filterErr, xmlErr    error
	htmlRead                      bool
	html                          *html.Node
	htmlErr                       error
}

func (d *document) readHTML() (*html.Node, error) {
	if !d.htmlRead {
		d.html, d.htmlErr = htmlquery.Parse(bytes.NewReader(d.body))
		d.htmlRead = true
	}
	return d.html, d.htmlErr
}

func (d *document) readJSON() (any, error) {
	if !d.jsonRead {
		decoder := json.NewDecoder(bytes.NewReader(d.body))
		decoder.UseNumber()
		d.jsonErr = decoder.Decode(&d.json)
		if d.jsonErr == nil {
			var extra any
			err := decoder.Decode(&extra)
			if !errors.Is(err, io.EOF) {
				d.jsonErr = errors.New("response must contain one JSON document")
				if err != nil {
					d.jsonErr = err
				}
			}
		}
		d.jsonRead = true
	}
	return d.json, d.jsonErr
}

func (d *document) readFilterJSON() (any, error) {
	if !d.filterRead {
		// jp's filter comparisons accept native numeric types, not json.Number.
		// Only normalized locations come from this view; values remain exact.
		d.filter, d.filterErr = oj.Parse(d.body)
		d.filterRead = true
	}
	return d.filter, d.filterErr
}

func (d *document) readXML() (*xmlquery.Node, error) {
	if !d.xmlRead {
		d.xml, d.xmlErr = xmlquery.Parse(bytes.NewReader(d.body))
		d.xmlRead = true
	}
	return d.xml, d.xmlErr
}
