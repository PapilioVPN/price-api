package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/httpgateway"
	"github.com/PapilioVPN/price-api/internal/platform/httpclient"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func configuration(target string, id int) domain.FetcherConfiguration {
	body := `{"token":{{json .Credentials.token}}}`
	return domain.FetcherConfiguration{ID: int64(id), Code: fmt.Sprint(id), ProviderID: 1,
		ProviderCode: "provider", GroupCode: "group", UpdatedAt: time.Unix(1, 0),
		Credentials: map[string]string{"token": fmt.Sprint(id)},
		Request: httpconfig.Request{Method: "POST", URL: target, Body: &body, Timeout: 2 * time.Second,
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}, "Cookie": {"session={{.Credentials.token}}"},
				"Content-Type": {"application/json"}, "X-Tag": {"one", "two"}},
			Query: url.Values{"token": {"{{.Credentials.token}}"}, "tag": {"one", "two"}}}}
}

type observedTransport struct {
	http.RoundTripper
	open, closed atomic.Int64
}

type observedBody struct {
	io.ReadCloser
	owner *observedTransport
}

func (b observedBody) Close() error {
	err := b.ReadCloser.Close()
	b.owner.open.Add(-1)
	b.owner.closed.Add(1)
	return err
}

func (o *observedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := o.RoundTripper.RoundTrip(request)
	if err == nil {
		o.open.Add(1)
		response.Body = observedBody{ReadCloser: response.Body, owner: o}
	}
	return response, err
}

func executor(client *http.Client, limit int64) (*Executor, *observedTransport) {
	transport := &observedTransport{RoundTripper: client.Transport}
	owned := *client
	owned.Transport = transport
	return &Executor{Gateway: httpgateway.Client{HTTP: &owned, MaxResponseBytes: limit}}, transport
}

func TestCollectionBoundsConcurrencyAndRetainsIndependentOutcomes(t *testing.T) {
	entered := make(chan struct{}, 30)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	var active, maximum, calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		current := active.Add(1)
		defer active.Add(-1)
		for previous := maximum.Load(); current > previous; previous = maximum.Load() {
			if maximum.CompareAndSwap(previous, current) {
				break
			}
		}
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		var data map[string]string
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data["token"] != r.URL.Query().Get("token") ||
			r.Header.Get("Authorization") != "Bearer "+data["token"] || r.Header.Get("Cookie") != "session="+data["token"] ||
			len(r.Header.Values("X-Tag")) != 2 || len(r.URL.Query()["tag"]) != 2 {
			t.Error("request bindings or repeated values were mixed across fetchers")
		}
		if data["token"] == "2" {
			w.WriteHeader(http.StatusUnauthorized)
		}
		io.WriteString(w, data["token"])
	}))
	defer server.Close()
	e, transport := executor(server.Client(), 4096)
	inputs := make([]domain.FetcherConfiguration, 30)
	for i := range inputs {
		inputs[i] = configuration(server.URL, i+1)
	}
	type batch struct {
		results []Result
		err     error
	}
	finished := make(chan batch, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { results, err := e.ExecuteMany(ctx, "batch", inputs, 3); finished <- batch{results, err} }()
	for range 3 {
		select {
		case <-entered:
		case <-ctx.Done():
			unblock()
			t.Fatal("three requests did not run concurrently")
		}
	}
	unblock()
	got := <-finished
	if got.err != nil || len(got.results) != 30 || maximum.Load() != 3 || calls.Load() != 30 ||
		transport.open.Load() != 0 || transport.closed.Load() != 30 {
		t.Fatalf("batch: count=%d max=%d calls=%d open=%d error=%v", len(got.results), maximum.Load(), calls.Load(), transport.open.Load(), got.err)
	}
	for i, result := range got.results {
		if result.Run.RunID != "batch" || result.Run.FetcherCode != inputs[i].Code ||
			result.Run.ProviderCode != "provider" || string(result.Response.Body) != fmt.Sprint(i+1) ||
			result.Run.StartedAt.IsZero() || result.Run.FinishedAt.Before(result.Run.StartedAt) || result.Run.HTTPStatusCode == nil {
			t.Fatalf("result membership/order/timing was lost at %d", i)
		}
		if i == 1 {
			if result.Run.Status != domain.FetcherError || result.Run.Error.Kind != domain.FailureHTTP ||
				*result.Run.HTTPStatusCode != 401 || !errors.Is(result.Err, domain.ErrHTTPStatus) {
				t.Fatal("authentication failure was not retained independently")
			}
		} else if result.Err != nil || result.Run.Error != nil || result.Run.Status != domain.FetcherSuccess {
			t.Fatalf("one failed source interrupted a sibling: %v", result.Err)
		}
	}
}

func TestPreparationReusesTemplatesButUsesCurrentCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Header.Get("Authorization")+" "+r.URL.Path+" "+r.URL.Query().Get("token"))
	}))
	defer server.Close()
	e, _ := executor(server.Client(), 4096)
	input := configuration(server.URL+"/{{path .Credentials.token}}", 1)
	first, err := e.prepared(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"initial", "updated", `a/b&c`} {
		input.Credentials = map[string]string{"token": token}
		got, err := e.Execute(context.Background(), "single", input)
		if err != nil || string(got.Response.Body) != "Bearer "+token+" /"+token+" "+token {
			t.Fatalf("fresh credentials were not bound in all request destinations: %v", err)
		}
	}
	second, err := e.prepared(input)
	if err != nil || first != second {
		t.Fatal("unchanged request templates were recompiled")
	}
	input.UpdatedAt = input.UpdatedAt.Add(time.Second)
	input.Request.URL = server.URL + "/changed"
	third, err := e.prepared(input)
	if err != nil || third == first {
		t.Fatal("new request revision retained the old plan")
	}
	got, err := e.Execute(context.Background(), "updated", input)
	if err != nil || !strings.Contains(string(got.Response.Body), "/changed") {
		t.Fatal("updated request was not sent")
	}
	e.Forget(input.ID)
	if _, found := e.plans.Load(input.ID); found {
		t.Fatal("forgotten fetcher retained its prepared request")
	}
}

func TestCollectionValidationAndEmptyInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected HTTP request") }))
	defer server.Close()
	e, _ := executor(server.Client(), 4096)
	for _, concurrency := range []int{0, -1} {
		if _, err := e.ExecuteMany(context.Background(), "batch", nil, concurrency); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid concurrency: %v", err)
		}
	}
	if _, err := e.Execute(context.Background(), "", configuration(server.URL, 1)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("missing run identity: %v", err)
	}
	if got, err := e.ExecuteMany(context.Background(), "empty", nil, math.MaxInt); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty input: count=%d error=%v", len(got), err)
	}
}

func TestRequestFailuresPreserveStatusAndNativeCauses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, strings.Repeat("x", 64))
		case "/truncated":
			w.Header().Set("Content-Length", "20")
			io.WriteString(w, "short")
		case "/timeout":
			w.Write([]byte("start"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	e, transport := executor(server.Client(), 32)
	for _, test := range []struct {
		path   string
		kind   domain.FailureKind
		cause  error
		status int
	}{
		{"/large", domain.FailureResponseTooLarge, httpclient.ErrResponseTooLarge, 401},
		{"/truncated", domain.FailureResponseRead, io.ErrUnexpectedEOF, 200},
		{"/timeout", domain.FailureTimeout, context.DeadlineExceeded, 200},
	} {
		t.Run(test.path, func(t *testing.T) {
			input := configuration(server.URL+test.path, 1)
			input.UpdatedAt = time.Time{}
			input.Request.Timeout = 100 * time.Millisecond
			got, err := e.Execute(context.Background(), "run", input)
			if !errors.Is(err, test.cause) || got.Run.Error == nil || got.Run.Error.Kind != test.kind ||
				got.Run.HTTPStatusCode == nil || *got.Run.HTTPStatusCode != test.status || got.Response.Body != nil || transport.open.Load() != 0 {
				t.Fatalf("failure/status/body cleanup: kind=%v error=%v", test.kind, err)
			}
		})
	}
	input := configuration(server.URL+"/{{.Credentials.missing}}", 99)
	got, err := e.Execute(context.Background(), "run", input)
	if err == nil || got.Run.Error.Kind != domain.FailureConfiguration || got.Run.HTTPStatusCode != nil {
		t.Fatal("missing credential reached HTTP")
	}
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	input = configuration(closed.URL+"?token=private-token", 100)
	got, err = e.Execute(context.Background(), "run", input)
	var native *url.Error
	if !errors.As(err, &native) || got.Run.Error.Kind != domain.FailureNetwork || strings.Contains(err.Error(), "private-token") ||
		strings.Contains(got.Run.Error.Message, "private-token") {
		t.Fatal("network cause lost or rendered credentials exposed")
	}
}
