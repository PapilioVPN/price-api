package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/httpclient"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func TestGatewayReusesConnectionsAndKeepsAuthenticationExplicit(t *testing.T) {
	var connections, redirected atomic.Int64
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirected" {
			redirected.Add(1)
		}
		if r.Header.Get("Cookie") != "explicit=value" || r.URL.Query().Get("token") != "a&b" || len(r.Header.Values("X-Tag")) != 2 {
			t.Error("request lost values or consumed shared authentication state")
		}
		http.SetCookie(w, &http.Cookie{Name: "implicit", Value: "not-for-next-request"})
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "/redirected")
			w.WriteHeader(http.StatusFound)
		}
		io.WriteString(w, "response")
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	target, _ := url.Parse(server.URL)
	client.Jar.SetCookies(target, []*http.Cookie{{Name: "implicit", Value: "shared"}})
	gateway := httpclient.Client{HTTP: client, MaxResponseBytes: 128}
	for _, path := range []string{"/first", "/second", "/redirect"} {
		got, err := gateway.Do(context.Background(), httpconfig.Request{Method: "GET", URL: server.URL + path, Timeout: time.Second,
			Query: url.Values{"token": {"a&b"}}, Headers: http.Header{"Cookie": {"explicit=value"}, "X-Tag": {"one", "two"}}})
		if err != nil || string(got.Body) != "response" {
			t.Fatalf("HTTP response: %v", err)
		}
		if path == "/redirect" && got.StatusCode != http.StatusFound {
			t.Fatal("configured redirect response was hidden")
		}
	}
	if connections.Load() != 1 || redirected.Load() != 0 {
		t.Fatalf("connections=%d redirects followed=%d", connections.Load(), redirected.Load())
	}
	if cookies := client.Jar.Cookies(target); len(cookies) != 1 || cookies[0].Value != "shared" {
		t.Fatal("gateway mutated caller cookie state")
	}
}

func TestGatewayLimitsAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wait":
			<-r.Context().Done()
		case "/truncated":
			w.Header().Set("Content-Length", "20")
			io.WriteString(w, "short")
		default:
			io.WriteString(w, "too-large")
		}
	}))
	defer server.Close()
	gateway := httpclient.Client{HTTP: server.Client(), MaxResponseBytes: 4}
	request := httpconfig.Request{Method: "GET", URL: server.URL, Timeout: time.Second}
	if _, err := gateway.Do(context.Background(), request); !errors.Is(err, httpclient.ErrResponseTooLarge) {
		t.Fatalf("size limit: %v", err)
	}
	gateway.MaxResponseBytes = 128
	request.URL += "/truncated"
	if _, err := gateway.Do(context.Background(), request); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("body read error: %v", err)
	}
	request.URL, request.Timeout = server.URL+"/wait", 30*time.Millisecond
	if _, err := gateway.Do(context.Background(), request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request timeout: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := gateway.Do(canceled, request); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
