package extraction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func source(format extractordomain.Format) domain.FetcherConfiguration {
	path := func(jsonPath, xmlPath string, missing extractordomain.MissingAction) *extractordomain.Field {
		if format == extractordomain.FormatXML {
			return &extractordomain.Field{Path: xmlPath, OnMissing: missing}
		}
		return &extractordomain.Field{Path: jsonPath, OnMissing: missing}
	}
	return domain.FetcherConfiguration{ID: 1, Code: "fetcher", ProviderCode: "provider", GroupCode: "domestic",
		Extractors: []domain.ExtractorConfiguration{{ID: 1, FetcherID: 1, Code: "quote", SymbolCode: "GOLD", Currency: "rial",
			Format: format, UpdatedAt: time.Unix(1, 0), Fields: extractordomain.Fields{
				Price:     path("$.price", "/quotes/price", extractordomain.MissingError),
				BuyPrice:  path("$.buy", "/quotes/@buy", extractordomain.MissingMarketClosed),
				SellPrice: path("$.sell", "/quotes/sell/text()", extractordomain.MissingError),
				Fee:       path("$.fee", "/quotes/fee", extractordomain.MissingOmit),
			}}}}
}

func completed() domain.FetcherRun {
	status := 200
	return domain.FetcherRun{RunID: "run", ProviderCode: "provider", FetcherCode: "fetcher", Status: domain.FetcherSuccess,
		HTTPStatusCode: &status, StartedAt: time.Unix(10, 0), FinishedAt: time.Unix(11, 0)}
}

func TestJSONAndXMLKeepIndependentIntegersAndRawValues(t *testing.T) {
	for _, test := range []struct {
		format                 extractordomain.Format
		body, rawPrice, rawBuy string
	}{
		{extractordomain.FormatJSON, `{"price":9007199254740993.99,"buy":"123.9","sell":0,"fee":-1.9}`, `9007199254740993.99`, `"123.9"`},
		{extractordomain.FormatXML, `<quotes buy="123.9"><price>9007199254740993.99</price><sell>0</sell><fee>-1.9</fee></quotes>`, `"9007199254740993.99"`, `"123.9"`},
	} {
		t.Run(string(test.format), func(t *testing.T) {
			var processor Processor
			fetched := completed()
			got, err := processor.Extract(context.Background(), source(test.format), fetched, domain.Response{Body: []byte(test.body)})
			if err != nil || len(got) != 1 || got[0].Err != nil {
				t.Fatalf("extract: count=%d error=%v", len(got), err)
			}
			result := got[0]
			if result.Quote.Status != domain.ExtractorSuccess || result.Run.Status != domain.ExtractorSuccess || result.Quote.Error != nil ||
				result.Run.Error != nil || result.Quote.ProviderCode != "provider" || result.Quote.GroupCode != "domestic" ||
				result.Quote.FetcherCode != "fetcher" || result.Quote.ExtractorCode != "quote" || result.Quote.SymbolCode != "GOLD" ||
				result.Quote.Currency != "rial" || !result.Quote.ObservedAt.Equal(fetched.FinishedAt) || result.Run.StartedAt.IsZero() ||
				result.Run.FinishedAt.Before(result.Run.StartedAt) {
				t.Fatal("observation identity, status or timing was lost")
			}
			fields := result.Quote.Fields
			for i, field := range []*domain.FieldResult{fields.Price, fields.BuyPrice, fields.SellPrice, fields.Fee} {
				want := []int64{9007199254740993, 123, 0, -1}[i]
				if field == nil || field.Value == nil || *field.Value != want || field.Status != domain.FieldAvailable || field.Error != nil {
					t.Fatalf("field %d lost integer conversion or zero: %+v", i, field)
				}
			}
			if string(fields.Price.Raw) != test.rawPrice || string(fields.BuyPrice.Raw) != test.rawBuy {
				t.Fatal("raw number or text changed")
			}
		})
	}
}

func TestMissingPoliciesAndPartialFields(t *testing.T) {
	var processor Processor
	input := source(extractordomain.FormatJSON)
	got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"price":25,"buy":null}`)})
	if err != nil || len(got) != 1 {
		t.Fatal(err)
	}
	quote := got[0].Quote
	if quote.Status != domain.ExtractorPartial || quote.Error != nil || got[0].Run.Error != nil || got[0].Err == nil ||
		*quote.Fields.Price.Value != 25 || quote.Fields.BuyPrice.Status != domain.FieldMarketClosed ||
		quote.Fields.BuyPrice.Error != nil || string(quote.Fields.BuyPrice.Raw) != "null" || quote.Fields.BuyPrice.Value != nil ||
		quote.Fields.SellPrice.Status != domain.FieldError || quote.Fields.SellPrice.Error.Kind != domain.FailureMissingPath ||
		quote.Fields.SellPrice.Raw != nil || quote.Fields.Fee.Status != domain.FieldOmitted || quote.Fields.Fee.Error != nil {
		t.Fatal("a missing field discarded usable values or mixed null, absent and closed outcomes")
	}
	input.Extractors[0].Fields.SellPrice = nil
	// The modified declaration needs its own revision, just as a persisted update does.
	input.Extractors[0].UpdatedAt = input.Extractors[0].UpdatedAt.Add(time.Second)
	input.Extractors[0].Fields.Price.OnMissing = extractordomain.MissingMarketClosed
	got, err = processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"buy":null}`)})
	if err != nil || got[0].Quote.Status != domain.ExtractorMarketClosed || got[0].Err != nil || got[0].Quote.Fields.SellPrice != nil {
		t.Fatal("all-closed outcome or unconfigured field was misclassified")
	}
	got, err = processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"price":1}`)})
	if err != nil || got[0].Err != nil || got[0].Quote.Status != domain.ExtractorSuccess || got[0].Quote.Fields.BuyPrice.Status != domain.FieldMarketClosed {
		t.Fatal("expected closure of one field invalidated an available sibling")
	}
}

func TestAmbiguousAndInvalidValuesPreserveRawAndSiblings(t *testing.T) {
	for _, value := range []string{`[1,2]`, `{"value":1}`, `true`, `"private-invalid-value"`, `9223372036854775808`} {
		t.Run(value, func(t *testing.T) {
			var processor Processor
			got, err := processor.Extract(context.Background(), source(extractordomain.FormatJSON), completed(),
				domain.Response{Body: []byte(`{"price":` + value + `,"sell":40}`)})
			if err != nil || len(got) != 1 || got[0].Err == nil {
				t.Fatalf("invalid field: %v", err)
			}
			field := got[0].Quote.Fields.Price
			if field.Status != domain.FieldError || field.Error.Kind != domain.FailureInvalidValue || field.Value != nil ||
				string(field.Raw) != value || *got[0].Quote.Fields.SellPrice.Value != 40 || got[0].Quote.Status != domain.ExtractorPartial ||
				strings.Contains(got[0].Err.Error(), "private-invalid-value") {
				t.Fatal("invalid value was changed, leaked or discarded its sibling")
			}
		})
	}
	var processor Processor
	input := source(extractordomain.FormatJSON)
	input.Extractors[0].Fields.Price.Path = "$.items[*].price"
	got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"items":[{"price":1},{"price":2}],"sell":3}`)})
	if err != nil || got[0].Quote.Fields.Price.Error.Kind != domain.FailureAmbiguousValue || string(got[0].Quote.Fields.Price.Raw) != "[1,2]" {
		t.Fatal("multiple matches were treated as a missing or arbitrary first price")
	}
}

func TestIntegerConversionBoundsAndTruncation(t *testing.T) {
	for _, test := range []struct {
		raw  string
		want int64
	}{
		{"9223372036854775807", math.MaxInt64}, {"-9223372036854775808", math.MinInt64},
		{"9223372036854775807.999", math.MaxInt64}, {"-9223372036854775808.999", math.MinInt64},
		{"9007199254740993.999999999999999", 9007199254740993}, {"-0.999", 0}, {"1.999e2", 199},
		{`" 123.99 "`, 123}, {"1e-300", 0},
	} {
		got, err := integer(json.RawMessage(test.raw))
		if err != nil || got != test.want {
			t.Fatalf("%s: got=%d want=%d error=%v", test.raw, got, test.want, err)
		}
	}
	for _, value := range []string{"9223372036854775808", "-9223372036854775809", "1e999999999", `"Inf"`, `"NaN"`, `"1/2"`} {
		if _, err := integer(json.RawMessage(value)); err == nil {
			t.Fatalf("invalid integer accepted: %s", value)
		}
	}
	if _, err := integer(json.RawMessage("9223372036854775808")); !errors.Is(err, strconv.ErrRange) {
		t.Fatal("overflow cause was lost")
	}
}

func TestPlanRevisionAndConcurrentDocuments(t *testing.T) {
	var processor Processor
	input := source(extractordomain.FormatJSON)
	first, err := processor.prepared(input.Extractors[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := processor.prepared(input.Extractors[0])
	if err != nil || first != second {
		t.Fatal("unchanged paths were recompiled")
	}
	var group sync.WaitGroup
	for n := range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(fmt.Sprintf(`{"price":%d,"sell":1}`, n))})
			if err != nil || len(got) != 1 || got[0].Quote.Fields.Price.Value == nil || *got[0].Quote.Fields.Price.Value != int64(n) {
				t.Error("document state leaked between concurrent runs")
			}
		}()
	}
	group.Wait()
	input.Extractors[0].UpdatedAt = input.Extractors[0].UpdatedAt.Add(time.Second)
	input.Extractors[0].Fields.Price.Path = "$.updated"
	third, err := processor.prepared(input.Extractors[0])
	if err != nil || third == first {
		t.Fatal("new mapping revision retained the old path")
	}
	got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"price":1,"updated":9}`)})
	if err != nil || *got[0].Quote.Fields.Price.Value != 9 {
		t.Fatal("updated path was not applied")
	}
	processor.Forget(input.Extractors[0].ID)
	if _, found := processor.plans.Load(input.Extractors[0].ID); found {
		t.Fatal("forgotten mapping retained its plan")
	}
	// Input definitions are not changed by preparation/extraction.
	if !reflect.DeepEqual(input.Extractors[0].Fields.Price, &extractordomain.Field{Path: "$.updated", OnMissing: extractordomain.MissingError}) {
		t.Fatal("configuration was mutated")
	}
}
