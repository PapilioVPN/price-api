package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Nullable unmarshals its value separately, so enforce strict nested fields here too.
func (r *Request) UnmarshalJSON(data []byte) error {
	type wire Request
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*wire)(r))
}

// Convert only wire representations here; declaration policy belongs to services.
func (r Request) configuration() (httpconfig.Request, error) {
	timeout, err := duration(r.Timeout, "request.timeout")
	if err != nil {
		return httpconfig.Request{}, err
	}
	return httpconfig.Request{Method: r.Method, URL: r.URL, Headers: r.Headers,
		Query: r.Query, Body: r.Body, Timeout: timeout}, nil
}

func duration(value, field string) (time.Duration, error) {
	result, err := time.ParseDuration(value)
	if err != nil {
		return 0, &domain.ValidationError{Field: field, Cause: err}
	}
	return result, nil
}

func (r CreateRequest) input() (domain.CreateInput, error) {
	request, err := r.Request.configuration()
	if err != nil {
		return domain.CreateInput{}, err
	}
	interval, err := duration(r.PollInterval, "poll_interval")
	if err != nil {
		return domain.CreateInput{}, err
	}
	return domain.CreateInput{ProviderID: r.ProviderID, Code: r.Code, Title: r.Title,
		IsActive: r.IsActive, Request: request, PollInterval: interval}, nil
}

func (r UpdateRequest) changes() (domain.Changes, error) {
	result := domain.Changes{Title: r.Title, IsActive: r.IsActive}
	if r.Request.IsNull() {
		result.Request.SetNull()
	} else if r.Request.IsSpecified() {
		request, err := r.Request.GetOrEmpty().configuration()
		if err != nil {
			return domain.Changes{}, err
		}
		result.Request = nullable.NewNullableWithValue(request)
	}
	if r.PollInterval.IsNull() {
		result.PollInterval.SetNull()
	} else if r.PollInterval.IsSpecified() {
		interval, err := duration(r.PollInterval.GetOrEmpty(), "poll_interval")
		if err != nil {
			return domain.Changes{}, err
		}
		result.PollInterval = nullable.NewNullableWithValue(interval)
	}
	return result, nil
}

func readID(w http.ResponseWriter, value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Invalid(w, "id", "Invalid ID")
		return 0, false
	}
	return id, true
}

func readIDs(w http.ResponseWriter, values []string, maxSize int) ([]int64, bool) {
	if len(values) == 0 || len(values) > maxSize {
		httpresponse.Invalid(w, "ids", "Invalid ID set size")
		return nil, false
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, ok := readID(w, value)
		if !ok {
			return nil, false
		}
		ids[i] = id
	}
	return ids, true
}
