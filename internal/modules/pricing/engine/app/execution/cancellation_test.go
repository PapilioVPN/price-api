package execution

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestCancellationClosesResponsesAndDoesNotReturnPartialWork(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "single"
		if batch {
			name = "collection"
		}
		t.Run(name, func(t *testing.T) {
			entered := make(chan struct{}, 10)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, "start")
				w.(http.Flusher).Flush()
				entered <- struct{}{}
				<-r.Context().Done()
			}))
			defer server.Close()
			e, transport := executor(server.Client(), 4096)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			finished := make(chan error, 1)
			go func() {
				if batch {
					inputs := make([]domain.FetcherConfiguration, 10)
					for i := range inputs {
						inputs[i] = configuration(server.URL, i+1)
					}
					results, err := e.ExecuteMany(ctx, "canceled", inputs, 1)
					if results != nil {
						t.Error("interrupted collection returned partial outcomes")
					}
					finished <- err
					return
				}
				result, err := e.Execute(ctx, "canceled", configuration(server.URL, 1))
				if result.Run.RunID != "" || result.Response.Body != nil {
					t.Error("interrupted single returned a completed outcome")
				}
				finished <- err
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("HTTP request did not start")
			}
			cancel()
			if err := <-finished; !errors.Is(err, context.Canceled) || transport.open.Load() != 0 {
				t.Fatalf("cancellation/cleanup: open=%d error=%v", transport.open.Load(), err)
			}
			if len(entered) != 0 {
				t.Fatal("queued requests started after cancellation")
			}
		})
	}
}
