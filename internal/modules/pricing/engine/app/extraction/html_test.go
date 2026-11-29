package extraction

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func TestHTMLBoardUsesXPathAndPreservesOriginalLocalizedPrice(t *testing.T) {
	input := source(extractordomain.FormatHTML)
	input.Extractors[0].Fields = extractordomain.Fields{
		Price:    &extractordomain.Field{Path: "//tr[td[normalize-space(.)='طلای ۱۸ عیار']]/td[2]/text()", OnMissing: extractordomain.MissingError},
		BuyPrice: &extractordomain.Field{Path: "//*[@id='buy']/@data-price", OnMissing: extractordomain.MissingMarketClosed},
	}
	// Real HTML includes void elements, unlike a well-formed XML document.
	body := []byte(`<!doctype html><html><head><meta charset="utf-8"></head><body><table><tr><td>طلای ۱۸ عیار</td><td>۲۴٫۶۰۴٫۱۰۰</td></tr></table><input id="buy" data-price="۲۴,۵۰۰,۰۰۰"></body></html>`)
	var processor Processor
	results, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: body})
	if err != nil || len(results) != 1 || results[0].Err != nil {
		t.Fatalf("HTML: %+v, %v", results, err)
	}
	quote := results[0].Quote
	if *quote.Fields.Price.Value != 24604100 || *quote.Fields.BuyPrice.Value != 24500000 || string(quote.Fields.Price.Raw) != `"۲۴٫۶۰۴٫۱۰۰"` {
		t.Fatalf("localized numeric notation or raw value lost: %+v", quote.Fields)
	}
	results, err = processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`<p>Market unavailable</p>`)})
	if err != nil || results[0].Quote.Fields.Price.Status != domain.FieldError || results[0].Quote.Fields.BuyPrice.Status != domain.FieldMarketClosed {
		t.Fatal("HTML absence bypassed configured per-field policies")
	}
}

func TestLocalizedNumbersDoNotChangeUnitsOrAcceptMalformedGrouping(t *testing.T) {
	for raw, want := range map[string]int64{
		`"2,667,100"`: 2667100, `"۲۴٬۶۰۴٬۱۰۰"`: 24604100, `"١٢٣٤"`: 1234,
		`"۱۲٫۵"`: 12, `"9,007,199,254,740,993"`: 9007199254740993,
	} {
		value, err := integer(json.RawMessage(raw))
		if err != nil || value != want {
			t.Fatalf("%s: %d, %v", raw, value, err)
		}
	}
	for _, raw := range []string{`"12,34"`, `"1,23,456"`, `"1 234"`, `"۱۲۳ تومان"`, `"۱٪"`} {
		if _, err := integer(json.RawMessage(raw)); err == nil {
			t.Fatalf("malformed price accepted: %s", raw)
		}
	}
}
