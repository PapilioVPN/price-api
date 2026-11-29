// Package redis stores bubble prices and latest valuation attempts by exact code.
package redis

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

const pricesKey = "bubbles:price"
const runsKey = "pricing:bubbles:runs"

type Repository struct{ Client *redis.Client }

func encode(value domain.Result) ([]byte, error) {
	if strings.TrimSpace(value.BubbleCode) == "" || strings.TrimSpace(value.RunID) == "" {
		return nil, domain.ErrInvalidRun
	}
	switch value.Status {
	case domain.StatusSuccess:
		if value.Error != nil || value.Price == nil {
			return nil, domain.ErrInvalidRun
		}
	case domain.StatusUnavailable, domain.StatusError:
		if value.Error == nil || value.Price != nil {
			return nil, domain.ErrInvalidRun
		}
	default:
		return nil, domain.ErrInvalidRun
	}
	return json.Marshal(value)
}

func decode(code, encoded string) (*domain.Result, error) {
	var value domain.Result
	if err := json.Unmarshal([]byte(encoded), &value); err != nil {
		return nil, fmt.Errorf("decode bubble calculation: %w", err)
	}
	if value.BubbleCode != code {
		return nil, fmt.Errorf("decode bubble calculation: mismatched bubble code")
	}
	return &value, nil
}

func decodeSet(codes []string, values []any) (map[string]domain.Result, error) {
	result := make(map[string]domain.Result, len(values))
	for i, raw := range values {
		if raw == nil {
			continue
		}
		encoded, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("decode bubble calculation: unexpected Redis value")
		}
		value, err := decode(codes[i], encoded)
		if err != nil {
			return nil, err
		}
		result[codes[i]] = *value
	}
	return result, nil
}
