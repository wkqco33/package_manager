package registry

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoRequestRetriesTransientStatuses(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt32(&calls, 1) {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "ok")
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL, RetryBaseDelay: time.Millisecond}
	resp, err := g.doRequest(http.MethodGet, server.URL+"/test", "application/json", nil, apiHTTPClient)
	if err != nil {
		t.Fatalf("doRequest failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 after retries", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("requests = %d, want 3 attempts", got)
	}
}

func TestDoRequestStopsAfterMaxAttempts(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL, RetryBaseDelay: time.Millisecond}
	resp, err := g.doRequest(http.MethodGet, server.URL+"/test", "application/json", nil, apiHTTPClient)
	if err != nil {
		t.Fatalf("doRequest failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want the final 502 response", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&calls); got != apiMaxAttempts {
		t.Fatalf("requests = %d, want %d attempts", got, apiMaxAttempts)
	}
}

func TestDoRequestDoesNotRetryClientErrors(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL, RetryBaseDelay: time.Millisecond}
	resp, err := g.doRequest(http.MethodGet, server.URL+"/test", "application/json", nil, apiHTTPClient)
	if err != nil {
		t.Fatalf("doRequest failed: %v", err)
	}
	defer resp.Body.Close()

	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("requests = %d, want a single attempt for 404", got)
	}
}

func TestAPIRetryDelayHonoursRetryAfter(t *testing.T) {
	g := &GitHubRegistry{RetryBaseDelay: 250 * time.Millisecond}
	resp := &http.Response{Header: http.Header{"Retry-After": []string{"2"}}}
	if got := g.apiRetryDelay(resp, 0); got != 2*time.Second {
		t.Fatalf("apiRetryDelay = %v, want 2s from Retry-After", got)
	}
	resp.Header.Set("Retry-After", "3600")
	if got := g.apiRetryDelay(resp, 0); got != apiMaxRetryDelay {
		t.Fatalf("apiRetryDelay = %v, want the %v cap", got, apiMaxRetryDelay)
	}
	resp.Header.Del("Retry-After")
	if got := g.apiRetryDelay(resp, 2); got != 250*time.Millisecond<<2 {
		t.Fatalf("apiRetryDelay = %v, want exponential backoff", got)
	}
	// Without an override the default step is used.
	defaultRegistry := &GitHubRegistry{}
	if got := defaultRegistry.retryBaseDelay(); got != defaultAPIRetryBaseDelay {
		t.Fatalf("retryBaseDelay = %v, want the default", got)
	}
}
