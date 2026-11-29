// Package execution prepares fetcher requests and materializes their HTTP outcomes.
// SQL reads, price extraction, persistence and follow-up events belong to later phases.
package execution

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Gateway returns a fully read, closed response, including status on body-read errors.
type Gateway interface {
	Do(context.Context, httpconfig.Request) (domain.Response, error)
}

// Result retains both safe run diagnostics and an inspectable native error cause.
// Response content is internal; do not serialize Result into task results or logs.
type Result struct {
	Run      domain.FetcherRun
	Response domain.Response
	Err      error
}

// Executor borrows a gateway and reuses immutable templates by request revision.
// It caches no configuration or credentials; each call supplies current bindings.
type Executor struct {
	Gateway Gateway
	plans   sync.Map
}

type plan struct {
	version time.Time
	request *httpconfig.PreparedRequest
}

// Forget releases preparation for a removed fetcher without changing stored data.
func (e *Executor) Forget(fetcherID int64) { e.plans.Delete(fetcherID) }

func (e *Executor) request(input domain.FetcherConfiguration) (httpconfig.Request, error) {
	prepared, err := e.prepared(input)
	if err != nil {
		return httpconfig.Request{}, &domain.RequestError{Kind: domain.FailureConfiguration, Cause: err}
	}
	rendered, err := httpconfig.Render(prepared, struct{ Credentials map[string]string }{Credentials: input.Credentials})
	if err != nil {
		return httpconfig.Request{}, &domain.RequestError{Kind: domain.FailureConfiguration, Cause: err}
	}
	return rendered, nil
}

func (e *Executor) prepared(input domain.FetcherConfiguration) (*httpconfig.PreparedRequest, error) {
	if !input.UpdatedAt.IsZero() {
		if cached, found := e.plans.Load(input.ID); found {
			prepared := cached.(plan)
			if prepared.version.Equal(input.UpdatedAt) {
				return prepared.request, nil
			}
		}
	}
	prepared, err := httpconfig.PrepareRequest(input.Request)
	if err == nil && !input.UpdatedAt.IsZero() {
		e.plans.Store(input.ID, plan{version: input.UpdatedAt, request: prepared})
	}
	return prepared, err
}

// outcome adapts one completed attempt; it performs no I/O or scheduling.
func outcome(runID string, input domain.FetcherConfiguration, started time.Time, response domain.Response, err error) Result {
	result := Result{Run: domain.FetcherRun{RunID: runID, ProviderCode: input.ProviderCode,
		FetcherCode: input.Code, StartedAt: started, FinishedAt: time.Now(), Status: domain.FetcherSuccess}, Response: response}
	if response.StatusCode != 0 {
		result.Run.HTTPStatusCode = &response.StatusCode
	}
	if err == nil && (response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices) {
		err = &domain.RequestError{Kind: domain.FailureHTTP, Cause: domain.ErrHTTPStatus}
	}
	if err != nil {
		var requestError *domain.RequestError
		if !errors.As(err, &requestError) {
			requestError = &domain.RequestError{Kind: domain.FailureNetwork, Cause: err}
		}
		result.Err = requestError
		result.Run.Status = domain.FetcherError
		result.Run.Error = &domain.Failure{Kind: requestError.Kind, Message: requestError.Error(), HTTPStatusCode: result.Run.HTTPStatusCode}
	}
	return result
}
