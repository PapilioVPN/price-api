package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/httpgateway"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func loginConfiguration(base string) domain.Login {
	body := `{"username":{{json .Inputs.username}}}`
	return domain.Login{ProviderID: 1, IsActive: true, UpdatedAt: time.Unix(1, 0),
		Inputs: map[string]string{"username": "test-only"},
		Steps: []domain.Step{{Code: "login", Request: httpconfig.Request{Method: "POST", URL: base + "/login",
			Timeout: time.Second, Body: &body, Headers: http.Header{"Content-Type": {"application/json"}}},
			Success: domain.ResponseCondition{StatusCodes: []int{200}},
			Capture: []domain.Capture{{Name: "token", Required: true, Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}}}}},
		Outputs: map[string]string{"Authorization": "Bearer {{.Values.token}}"}}
}

func TestConfiguredLoginFallbackAndProfile(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		t.Run(fmt.Sprint(fallback), func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.URL.Path {
				case "/login", "/fallback":
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["username"] != `user"&/فارسی` {
						t.Error("request did not preserve JSON input")
					}
					if r.URL.Path == "/login" && fallback {
						io.WriteString(w, `{"token":null}`)
						return
					}
					io.WriteString(w, `{"token":"ready-token"}`)
				case "/profile":
					if r.Header.Get("Authorization") != "Bearer ready-token" || !reflect.DeepEqual(r.URL.Query()["tag"], []string{"one", "two"}) {
						t.Error("profile request did not consume captures or repeated query values")
					}
					http.SetCookie(w, &http.Cookie{Name: "session", Value: "session-value"})
					w.Header().Set("X-Account", "account-value")
					io.WriteString(w, `<profile><id>9007199254740993</id></profile>`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer server.Close()
			input := loginConfiguration(server.URL)
			input.Inputs["username"] = `user"&/فارسی`
			input.Steps[0].Capture[0].Required = false
			recovery := input.Steps[0]
			recovery.Code, recovery.Request.URL = "fallback", server.URL+"/fallback"
			recovery.When = &domain.StepCondition{Step: "login", Match: domain.ResponseCondition{Checks: []domain.Check{{
				Selector: input.Steps[0].Capture[0].Selector, Operator: domain.CompareAbsentOrNull}}}}
			input.Steps = append(input.Steps, recovery, domain.Step{Code: "profile",
				Request: httpconfig.Request{Method: "GET", URL: server.URL + "/profile", Timeout: time.Second,
					Headers: http.Header{"Authorization": {"Bearer {{.Values.token}}"}}, Query: url.Values{"tag": {"one", "two"}}},
				Success: domain.ResponseCondition{StatusCodes: []int{200}}, Capture: []domain.Capture{
					{Name: "id", Required: true, Selector: domain.Selector{Source: domain.ValueXPath, Path: "/profile/id"}},
					{Name: "session", Required: true, Selector: domain.Selector{Source: domain.ValueCookie, Path: "session"}},
					{Name: "account", Required: true, Selector: domain.Selector{Source: domain.ValueHeader, Path: "X-Account"}},
					{Name: "token", Selector: domain.Selector{Source: domain.ValueHeader, Path: "X-Optional"}},
				}})
			input.Outputs = map[string]string{"Authorization": "Bearer {{.Values.token}}", "id": "{{.Values.id}}",
				"session": "{{.Values.session}}", "account": "{{.Values.account}}"}
			executor := &Executor{Gateway: httpgateway.Client{HTTP: server.Client(), MaxResponseBytes: 4096}}
			got, err := executor.Execute(context.Background(), input)
			want := map[string]string{"Authorization": "Bearer ready-token", "id": "9007199254740993", "session": "session-value", "account": "account-value"}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("credentials: %v error=%v", got, err)
			}
			wantCalls := int64(2)
			if fallback {
				wantCalls = 3
			}
			if calls.Load() != wantCalls {
				t.Fatalf("requests=%d want=%d", calls.Load(), wantCalls)
			}
		})
	}
}

func TestExecutionFailsWithoutPartialCredentials(t *testing.T) {
	for _, body := range []string{`{}`, `{"token":null}`, `{"token":["a","b"]}`, `invalid-json`, `{"token":"secret"} trailing`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }))
			defer server.Close()
			input := loginConfiguration(server.URL)
			if strings.Contains(body, "[") {
				input.Steps[0].Capture[0].Selector.Path = "$.token[*]"
			}
			executor := &Executor{Gateway: httpgateway.Client{HTTP: server.Client(), MaxResponseBytes: 4096}}
			if got, err := executor.Execute(context.Background(), input); err == nil || got != nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("failed extraction returned data or exposed body: credentials=%v error=%v", got, err)
			}
		})
	}
}

func TestPreparationReuseAndConcurrentBindings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(map[string]string{"token": input["username"]})
	}))
	defer server.Close()
	executor := &Executor{Gateway: httpgateway.Client{HTTP: server.Client(), MaxResponseBytes: 4096}}
	input := loginConfiguration(server.URL)
	first, err := executor.prepared(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := executor.prepared(input)
	if err != nil || first != second {
		t.Fatal("unchanged configuration was recompiled")
	}
	var group sync.WaitGroup
	for n := range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			local := input
			local.Inputs = map[string]string{"username": fmt.Sprint(n)}
			got, err := executor.Execute(context.Background(), local)
			if err != nil || got["Authorization"] != "Bearer "+fmt.Sprint(n) {
				t.Errorf("bindings leaked across executions: %v", err)
			}
		}()
	}
	group.Wait()
	input.UpdatedAt = input.UpdatedAt.Add(time.Second)
	input.Outputs = map[string]string{"token": "{{.Values.token}}"}
	third, err := executor.prepared(input)
	if err != nil || third == first {
		t.Fatal("updated configuration reused stale preparation")
	}
	executor.Forget(input.ProviderID)
	if _, found := executor.plans.Load(input.ProviderID); found {
		t.Fatal("deleted configuration retained preparation")
	}
}

func TestInvalidLaterPathPreventsAllRequests(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	input := loginConfiguration(server.URL)
	later := input.Steps[0]
	later.Code, later.Capture = "later", []domain.Capture{{Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$["}}}
	input.Steps = append(input.Steps, later)
	executor := &Executor{Gateway: httpgateway.Client{HTTP: server.Client(), MaxResponseBytes: 4096}}
	if _, err := executor.Execute(context.Background(), input); err == nil || calls.Load() != 0 {
		t.Fatal("invalid later path reached HTTP")
	}
}
