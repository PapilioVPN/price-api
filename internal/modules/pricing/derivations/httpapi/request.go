package httpapi

import (
	"errors"
	"fmt"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

func (r SaveRequest) configuration() (domain.Configuration, error) {
	if r.RoundingIncrement == nil {
		return domain.Configuration{}, &domain.ValidationError{Field: "rounding_increment", Cause: errors.New("an explicit non-null value is required")}
	}
	return domain.Configuration{SourceAssetCode: r.SourceAssetCode, Multiplier: r.Multiplier,
		Divisor: r.Divisor, RoundingIncrement: *r.RoundingIncrement}, nil
}

func (r SaveManyRequest) configurations(maxSize int) ([]domain.SaveInput, error) {
	if r.Items == nil || len(*r.Items) == 0 || len(*r.Items) > maxSize {
		return nil, &domain.ValidationError{Field: "items", Cause: errors.New("a nonempty collection within the configured maximum is required")}
	}
	inputs := make([]domain.SaveInput, len(*r.Items))
	for i, item := range *r.Items {
		input, err := item.configuration()
		if err != nil {
			return nil, fmt.Errorf("items[%d]: %w", i, err)
		}
		inputs[i] = domain.SaveInput{AssetCode: item.AssetCode, Configuration: input}
	}
	return inputs, nil
}
