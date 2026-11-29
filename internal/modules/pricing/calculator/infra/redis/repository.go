// Package redis stores final asset prices and latest calculator attempts by code.
package redis

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	chartdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
)

const pricesKey = "assets:price"
const runsKey = "pricing:calculator:runs"

type Repository struct {
	Client  *redis.Client
	Candles *chartredis.Buffer
}

func encode(value domain.Result) ([]byte, error) {
	if strings.TrimSpace(value.AssetCode) == "" || strings.TrimSpace(value.RunID) == "" || value.AssetID <= 0 {
		return nil, domain.ErrInvalidInput
	}
	switch value.Status {
	case domain.StatusSuccess:
		if value.Error != nil || (value.Amounts.Price == nil && value.Amounts.BuyPrice == nil && value.Amounts.SellPrice == nil) {
			return nil, domain.ErrInvalidInput
		}
	case domain.StatusUnavailable, domain.StatusError:
		if value.Error == nil {
			return nil, domain.ErrInvalidInput
		}
	default:
		return nil, domain.ErrInvalidInput
	}
	return json.Marshal(value)
}

func decode(code, encoded string) (*domain.Result, error) {
	var value domain.Result
	if err := json.Unmarshal([]byte(encoded), &value); err != nil {
		return nil, fmt.Errorf("decode asset calculation: %w", err)
	}
	if value.AssetCode != code {
		return nil, fmt.Errorf("decode asset calculation: mismatched asset code")
	}
	return &value, nil
}

func chartObservation(value domain.Result) chartdomain.Observation {
	return chartdomain.Observation{ID: fmt.Sprintf("a:%d:%d:%s", value.AssetID, value.CalculatedAt.UnixNano(), value.RunID),
		AssetID: value.AssetID, Timestamp: value.CalculatedAt.UnixMilli(), Price: *value.Amounts.Price}
}
