package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type priceEvents struct {
	calls []string
	codes []string
	fail  string
}

func (p *priceEvents) submit(kind string, codes []string) (domain.Run, error) {
	p.calls = append(p.calls, kind)
	p.codes = append([]string{}, codes...)
	if kind == p.fail {
		return domain.Run{}, context.DeadlineExceeded
	}
	return domain.Run{ID: kind}, nil
}
func (p *priceEvents) PublishPriceSaved(_ context.Context, c string) (domain.Run, error) {
	return p.submit("bubble", []string{c})
}
func (p *priceEvents) PublishPricesSaved(_ context.Context, c []string) (domain.Run, error) {
	return p.submit("bubbles", c)
}
func (p *priceEvents) PublishDerivationSourceSaved(_ context.Context, c string) (domain.Run, error) {
	return p.submit("derivation", []string{c})
}
func (p *priceEvents) PublishDerivationSourcesSaved(_ context.Context, c []string) (domain.Run, error) {
	return p.submit("derivations", c)
}
func TestSavedPricePublicationFiltersFailuresAndRetainsPartialReceipts(t *testing.T) {
	for _, fail := range []string{"", "bubble", "derivation"} {
		queue := &priceEvents{fail: fail}
		got, err := services.PublishPrice(context.Background(), queue, nil, domain.Result{Status: domain.StatusSuccess, AssetCode: "EXACT"})
		if fail == "" {
			if err != nil || got.BubbleTaskID != "bubble" || got.DerivationTaskID != "derivation" {
				t.Fatal(got, err)
			}
		} else if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("native cause lost", err)
		}
		if fail == "bubble" && len(queue.calls) != 2 {
			t.Fatal("independent derivation event was suppressed")
		}
		if fail == "derivation" && got.BubbleTaskID != "bubble" {
			t.Fatal("accepted first event lost", got)
		}
	}
	queue := &priceEvents{}
	values := []domain.Result{{Status: domain.StatusSuccess, AssetCode: "A"}, {Status: domain.StatusUnavailable, AssetCode: "B"}, {Status: domain.StatusSuccess, AssetCode: "A"}, {Status: domain.StatusSuccess, AssetCode: "C"}}
	if _, err := services.PublishPrices(context.Background(), queue, nil, values); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(queue.calls, []string{"bubbles", "derivations"}) || !reflect.DeepEqual(queue.codes, []string{"A", "C"}) {
		t.Fatal("publication grew per result or included failed prices", queue)
	}
	queue = &priceEvents{}
	if _, err := services.PublishPrices(context.Background(), queue, nil, []domain.Result{{Status: domain.StatusError}}); err != nil || len(queue.calls) != 0 {
		t.Fatal("failed results published", err)
	}
}

type outgoingPrices struct {
	singles []domain.Result
	sets    [][]domain.Result
	err     error
}

func (p *outgoingPrices) PublishPrice(_ context.Context, value domain.Result) error {
	p.singles = append(p.singles, value)
	return p.err
}

func (p *outgoingPrices) PublishPrices(_ context.Context, values []domain.Result) error {
	p.sets = append(p.sets, values)
	return p.err
}

func TestOutgoingPricesUseSeparateSingleAndSetPaths(t *testing.T) {
	queue, publisher := &priceEvents{}, &outgoingPrices{}
	value := domain.Result{Status: domain.StatusSuccess, AssetCode: "gold18"}
	if _, err := services.PublishPrice(t.Context(), queue, publisher, value); err != nil {
		t.Fatal(err)
	}
	if len(publisher.singles) != 1 || len(publisher.sets) != 0 {
		t.Fatal("single used batch path")
	}
	values := []domain.Result{value, {Status: domain.StatusUnavailable, AssetCode: "missing"}, value,
		{Status: domain.StatusSuccess, AssetCode: "mazane18"}}
	if _, err := services.PublishPrices(t.Context(), queue, publisher, values); err != nil {
		t.Fatal(err)
	}
	if len(publisher.singles) != 1 || len(publisher.sets) != 1 || len(publisher.sets[0]) != 2 {
		t.Fatal("set was split or failed/duplicate results sent")
	}
	if _, err := services.PublishPrice(t.Context(), queue, publisher, domain.Result{Status: domain.StatusError}); err != nil || len(publisher.singles) != 1 {
		t.Fatal("failed price sent", err)
	}
	publisher.err = context.DeadlineExceeded
	queue.calls = nil
	if _, err := services.PublishPrice(t.Context(), queue, publisher, value); !errors.Is(err, context.DeadlineExceeded) || !reflect.DeepEqual(queue.calls, []string{"bubble", "derivation"}) {
		t.Fatal("outbox failure lost or dependent events suppressed", err)
	}
}
