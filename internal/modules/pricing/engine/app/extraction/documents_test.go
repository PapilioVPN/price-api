package extraction

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func TestJSONPathFiltersSelectExactNumbers(t *testing.T) {
	for _, path := range []string{
		`$.items[?(@.code == "gold")].price`, `$.items[?(@.id == 1)].price`, `$.items[?(@.level == 1.5)].price`,
	} {
		var processor Processor
		input := source(extractordomain.FormatJSON)
		input.Extractors[0].Fields = extractordomain.Fields{Price: &extractordomain.Field{Path: path, OnMissing: extractordomain.MissingError}}
		got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(
			`{"items":[{"id":1,"code":"gold","level":1.5,"price":9007199254740993.99},{"id":2,"code":"silver","level":2,"price":10}]}`)})
		if err != nil || len(got) != 1 || got[0].Err != nil || got[0].Quote.Fields.Price.Value == nil ||
			*got[0].Quote.Fields.Price.Value != 9007199254740993 || string(got[0].Quote.Fields.Price.Raw) != "9007199254740993.99" {
			t.Fatalf("filter lost exact value or matched the wrong record: path=%s error=%v", path, err)
		}
	}
}

func TestDocumentFailuresRemainDistinctFromMissingPaths(t *testing.T) {
	for _, test := range []struct {
		format extractordomain.Format
		body   string
	}{
		{extractordomain.FormatJSON, `{"price":`}, {extractordomain.FormatJSON, `{"price":1} {"price":2}`},
		{extractordomain.FormatXML, `<quotes><price>1</quotes>`}, {extractordomain.FormatXML, ``},
	} {
		var processor Processor
		input := source(test.format)
		got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(test.body)})
		if err != nil || len(got) != 1 || got[0].Err == nil || got[0].Quote.Status != domain.ExtractorError ||
			got[0].Run.Error == nil || got[0].Run.Error.Kind != domain.FailureInvalidDocument {
			t.Fatalf("invalid document was interpreted as field absence: format=%s error=%v", test.format, err)
		}
		for _, field := range []*domain.FieldResult{got[0].Quote.Fields.Price, got[0].Quote.Fields.BuyPrice, got[0].Quote.Fields.SellPrice, got[0].Quote.Fields.Fee} {
			if field == nil || field.Status != domain.FieldError || field.Error.Kind != domain.FailureInvalidDocument || field.Value != nil || field.Raw != nil {
				t.Fatal("document failure turned into closure/omission or retained a stale price")
			}
		}
	}
	var processor Processor
	got, err := processor.Extract(context.Background(), source(extractordomain.FormatJSON), completed(), domain.Response{Body: []byte(`{"price":?}`)})
	var syntax *json.SyntaxError
	if err != nil || !errors.As(got[0].Err, &syntax) {
		t.Fatal("native JSON parser cause was lost")
	}
}

func TestMappingAndFieldFailuresDoNotDiscardSiblingResults(t *testing.T) {
	input := source(extractordomain.FormatXML)
	input.Extractors[0].Fields = extractordomain.Fields{Price: &extractordomain.Field{Path: "/quotes/price", OnMissing: extractordomain.MissingError}}
	other := input.Extractors[0]
	other.ID, other.Code, other.SymbolCode, other.Currency, other.Format = 2, "other", "GLOBAL_GOLD", "usd", extractordomain.FormatJSON
	other.Fields = extractordomain.Fields{Price: &extractordomain.Field{Path: "$.price", OnMissing: extractordomain.MissingError}}
	input.Extractors = append(input.Extractors, other)
	var processor Processor
	got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`<quotes><price>25.8</price></quotes>`)})
	if err != nil || len(got) != 2 || got[0].Err != nil || *got[0].Quote.Fields.Price.Value != 25 ||
		got[1].Quote.Status != domain.ExtractorError || got[1].Quote.Error.Kind != domain.FailureInvalidDocument ||
		got[1].Quote.SymbolCode != "GLOBAL_GOLD" || got[1].Quote.Currency != "usd" || got[1].Quote.ExtractorCode != "other" {
		t.Fatal("one mapping failure discarded another mapping or mixed symbol identity")
	}
	// Invalid configuration for one field must leave the other usable fields intact.
	input = source(extractordomain.FormatJSON)
	input.Extractors[0].ID = 3
	input.Extractors[0].Fields.BuyPrice.Path = "$["
	got, err = processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`{"price":4,"sell":5}`)})
	if err != nil || got[0].Quote.Status != domain.ExtractorPartial || *got[0].Quote.Fields.Price.Value != 4 ||
		*got[0].Quote.Fields.SellPrice.Value != 5 || got[0].Quote.Fields.BuyPrice.Error.Kind != domain.FailureConfiguration {
		t.Fatal("one invalid selector discarded valid fields")
	}
}

func TestFailedFetchSkipsParsingAndExtractorExecution(t *testing.T) {
	input := source(extractordomain.FormatJSON)
	input.Extractors[0].Fields.Price.Path = "$["
	fetched := completed()
	fetched.Status = domain.FetcherError
	statusCode := 401
	fetched.Error = &domain.Failure{Kind: domain.FailureHTTP, Message: "HTTP failure", HTTPStatusCode: &statusCode}
	var processor Processor
	got, err := processor.Extract(context.Background(), input, fetched, domain.Response{Body: []byte("private-invalid-document")})
	if err != nil || len(got) != 1 || got[0].Quote.Status != domain.ExtractorFetchFailed || got[0].Run.Status != domain.ExtractorFetchFailed ||
		got[0].Quote.Error != fetched.Error || !got[0].Run.StartedAt.IsZero() || !got[0].Run.FinishedAt.Equal(fetched.FinishedAt) || got[0].Err != nil {
		t.Fatal("failed HTTP attempt was counted as an extractor execution")
	}
	if _, prepared := processor.plans.Load(input.Extractors[0].ID); prepared {
		t.Fatal("skipped mapping was compiled")
	}
	for _, field := range []*domain.FieldResult{got[0].Quote.Fields.Price, got[0].Quote.Fields.BuyPrice, got[0].Quote.Fields.SellPrice, got[0].Quote.Fields.Fee} {
		if field == nil || field.Value != nil || field.Raw != nil || field.Status != domain.FieldError || field.Error != fetched.Error {
			t.Fatal("failed fetch retained fabricated or old quote fields")
		}
	}
}

func TestXMLPlansAreSafeAcrossConcurrentResponses(t *testing.T) {
	input := source(extractordomain.FormatXML)
	input.Extractors[0].Fields = extractordomain.Fields{Price: &extractordomain.Field{Path: "/quotes/price", OnMissing: extractordomain.MissingError}}
	var processor Processor
	if _, err := processor.prepared(input.Extractors[0]); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`<quotes><price>19</price></quotes>`)})
			if err != nil || len(got) != 1 || got[0].Err != nil || *got[0].Quote.Fields.Price.Value != 19 {
				t.Error("shared XPath plan retained response state")
			}
		}()
	}
	group.Wait()
}

func TestCancellationEmptyMappingsAndInvalidConfiguration(t *testing.T) {
	var processor Processor
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := processor.Extract(ctx, source(extractordomain.FormatJSON), completed(), domain.Response{}); got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled extraction returned outcomes")
	}
	ctx, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if got, err := processor.Extract(ctx, source(extractordomain.FormatJSON), completed(), domain.Response{}); got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("deadline was ignored")
	}
	input := source(extractordomain.FormatJSON)
	input.Extractors = nil
	if got, err := processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte("not-json")}); err != nil || got == nil || len(got) != 0 {
		t.Fatal("empty mapping set parsed the response")
	}
	input = source(extractordomain.FormatJSON)
	input.Extractors[0].Fields = extractordomain.Fields{}
	got, err := processor.Extract(context.Background(), input, completed(), domain.Response{})
	if err != nil || got[0].Quote.Status != domain.ExtractorError || got[0].Quote.Error.Kind != domain.FailureConfiguration {
		t.Fatal("empty field declaration was treated as success")
	}
	input = source(extractordomain.FormatXML)
	input.Extractors[0].Fields.Price.Path = "number(/quotes/price)"
	got, err = processor.Extract(context.Background(), input, completed(), domain.Response{Body: []byte(`<quotes><price>1</price><sell>2</sell></quotes>`)})
	if err != nil || got[0].Quote.Fields.Price.Error.Kind != domain.FailureConfiguration || *got[0].Quote.Fields.SellPrice.Value != 2 {
		t.Fatal("scalar XPath became a missing path or discarded valid fields")
	}
	if strings.Contains(got[0].Err.Error(), "<quotes>") {
		t.Fatal("response body leaked into diagnostics")
	}
}
