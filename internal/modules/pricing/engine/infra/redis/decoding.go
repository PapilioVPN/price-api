package redis

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func decodeStatistics(values map[string]string) (domain.Statistics, error) {
	var result domain.Statistics
	for _, counter := range []struct {
		name   string
		target *int64
	}{
		{"runs", &result.Runs}, {"errors", &result.Errors}, {"consecutive_errors", &result.ConsecutiveErrors},
	} {
		if value, exists := values[counter.name]; exists {
			number, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return result, err
			}
			*counter.target = number
		}
	}
	for _, timestamp := range []struct {
		name   string
		target **time.Time
	}{
		{"last_success_at", &result.LastSuccessAt}, {"last_error_at", &result.LastErrorAt},
	} {
		if value, exists := values[timestamp.name]; exists {
			parsed, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				return result, err
			}
			*timestamp.target = &parsed
		}
	}
	if value, exists := values["last_error"]; exists {
		if err := json.Unmarshal([]byte(value), &result.LastError); err != nil {
			return result, err
		}
	}
	return result, nil
}

func decodeFetcher(values map[string]string) (*domain.FetcherState, error) {
	if len(values) == 0 {
		return nil, nil
	}
	var result domain.FetcherState
	if err := json.Unmarshal([]byte(values["latest"]), &result.Latest); err != nil {
		return nil, err
	}
	statistics, err := decodeStatistics(values)
	if err != nil {
		return nil, err
	}
	result.Statistics = statistics
	return &result, nil
}

func decodeExtractor(values map[string]string) (*domain.ExtractorState, error) {
	if len(values) == 0 {
		return nil, nil
	}
	var result domain.ExtractorState
	if err := json.Unmarshal([]byte(values["latest"]), &result.Latest); err != nil {
		return nil, err
	}
	statistics, err := decodeStatistics(values)
	if err != nil {
		return nil, err
	}
	result.Statistics = statistics
	if value, exists := values["last_field_errors"]; exists {
		if err := json.Unmarshal([]byte(value), &result.LastFieldErrors); err != nil {
			return nil, err
		}
	}
	return &result, nil
}

// Hash order is unspecified; stable code order keeps quote reads reproducible.
func decodeQuotes(values map[string]string) ([]domain.Quote, error) {
	codes := make([]string, 0, len(values))
	for code := range values {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	result := make([]domain.Quote, 0, len(values))
	for _, code := range codes {
		var quote domain.Quote
		if err := json.Unmarshal([]byte(values[code]), &quote); err != nil {
			return nil, err
		}
		result = append(result, quote)
	}
	return result, nil
}
