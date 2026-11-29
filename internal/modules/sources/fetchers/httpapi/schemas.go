package httpapi

import (
	"net/http"
	"net/url"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
)

// Request describes one outbound request; durations use strings, never nanoseconds.
type Request struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Headers http.Header `json:"headers"`
	Query   url.Values  `json:"query"`
	Body    *string     `json:"body"`
	Timeout string      `json:"timeout"`
}

type CreateRequest struct {
	ProviderID   int64                   `json:"provider_id"`
	Code         string                  `json:"code"`
	Title        string                  `json:"title"`
	IsActive     nullable.Nullable[bool] `json:"is_active"`
	Request      Request                 `json:"request"`
	PollInterval string                  `json:"poll_interval"`
}

// UpdateRequest preserves omission, null and false; Request replaces the entire request.
// Code and ProviderID are immutable and are not accepted here.
type UpdateRequest struct {
	Title        nullable.Nullable[string]  `json:"title"`
	IsActive     nullable.Nullable[bool]    `json:"is_active"`
	Request      nullable.Nullable[Request] `json:"request"`
	PollInterval nullable.Nullable[string]  `json:"poll_interval"`
}

type FetcherResponse struct {
	ID           int64     `json:"id"`
	ProviderID   int64     `json:"provider_id"`
	Code         string    `json:"code"`
	Title        string    `json:"title"`
	IsActive     bool      `json:"is_active"`
	Request      Request   `json:"request"`
	PollInterval string    `json:"poll_interval"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func fetcherResponse(input domain.Fetcher) FetcherResponse {
	return FetcherResponse{
		ID: input.ID, ProviderID: input.ProviderID, Code: input.Code, Title: input.Title,
		IsActive: input.IsActive, PollInterval: input.PollInterval.String(),
		Request: Request{Method: input.Request.Method, URL: input.Request.URL,
			Headers: input.Request.Headers, Query: input.Request.Query, Body: input.Request.Body,
			Timeout: input.Request.Timeout.String()},
		CreatedAt: input.CreatedAt, UpdatedAt: input.UpdatedAt,
	}
}

func fetcherResponses(inputs []domain.Fetcher) []FetcherResponse {
	items := make([]FetcherResponse, len(inputs))
	for i, input := range inputs {
		items[i] = fetcherResponse(input)
	}
	return items
}
