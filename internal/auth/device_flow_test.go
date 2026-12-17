package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// isolateDeviceFlow redirects the GitHub endpoints to the test server and keeps
// the device flow fast and side-effect free.
func isolateDeviceFlow(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	oldDevice, oldToken, oldBrowser := deviceCodeURL, tokenURL, openBrowser
	t.Cleanup(func() {
		deviceCodeURL, tokenURL, openBrowser = oldDevice, oldToken, oldBrowser
	})
	deviceCodeURL = server.URL + "/device/code"
	tokenURL = server.URL + "/access_token"
	openBrowser = func(string) error { return nil }
	return server
}

func deviceHandler(t *testing.T, tokenResponses []string) http.Handler {
	t.Helper()
	return deviceHandlerWithExpiry(t, tokenResponses, 60)
}

func deviceHandlerWithExpiry(t *testing.T, tokenResponses []string, expiresIn int) http.Handler {
	t.Helper()
	var polls int32
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device/code":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"device_code":"device-123","user_code":"ABCD-EFGH","verification_uri":"https://github.com/login/device","expires_in":%d}`, expiresIn)
		case "/access_token":
			index := int(atomic.AddInt32(&polls, 1)) - 1
			if index >= len(tokenResponses) {
				index = len(tokenResponses) - 1
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, tokenResponses[index])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestDeviceLoginStoresTokenAfterPendingPolls(t *testing.T) {
	isolateDeviceFlow(t, deviceHandler(t, []string{
		`{"error":"authorization_pending"}`,
		`{"access_token":"gho_test_token","token_type":"bearer"}`,
	}))
	oldStore := store
	store = &memoryStore{}
	t.Cleanup(func() { store = oldStore })

	var out strings.Builder
	if err := deviceLoginWithPollFloor(context.Background(), &out, time.Millisecond); err != nil {
		t.Fatalf("deviceLogin failed: %v", err)
	}

	if got := store.(*memoryStore).token; got != "gho_test_token" {
		t.Fatalf("stored token = %q, want gho_test_token", got)
	}
	if !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("output = %q, want the user code", out.String())
	}
	if !strings.Contains(out.String(), "로그인이 완료") {
		t.Fatalf("output = %q, want the completion message", out.String())
	}
}

func TestDeviceLoginKeepsPollingAfterSlowDown(t *testing.T) {
	isolateDeviceFlow(t, deviceHandler(t, []string{
		`{"error":"slow_down"}`,
		`{"access_token":"gho_unused"}`,
	}))
	oldStore := store
	store = &memoryStore{}
	t.Cleanup(func() { store = oldStore })

	// slow_down increases the interval beyond the context deadline, so the call
	// must return the context error instead of failing the flow.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := deviceLoginWithPollFloor(ctx, &strings.Builder{}, time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want the context deadline", err)
	}
}

func TestDeviceLoginExpiresWhenCodeTimesOut(t *testing.T) {
	isolateDeviceFlow(t, deviceHandlerWithExpiry(t, []string{`{"error":"authorization_pending"}`}, 0))
	oldStore := store
	store = &memoryStore{}
	t.Cleanup(func() { store = oldStore })

	err := deviceLoginWithPollFloor(context.Background(), &strings.Builder{}, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "만료") {
		t.Fatalf("error = %v, want an expiry error", err)
	}
}

func TestDeviceLoginReportsTerminalErrors(t *testing.T) {
	tests := map[string]struct {
		response string
		want     string
	}{
		"access denied": {response: `{"error":"access_denied"}`, want: "거부"},
		"expired token": {response: `{"error":"expired_token"}`, want: "만료"},
		"other error":   {response: `{"error":"invalid_scope","error_description":"bad scope"}`, want: "bad scope"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			isolateDeviceFlow(t, deviceHandler(t, []string{tc.response}))
			oldStore := store
			store = &memoryStore{}
			t.Cleanup(func() { store = oldStore })

			err := deviceLoginWithPollFloor(context.Background(), &strings.Builder{}, time.Millisecond)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestDeviceLoginRejectsDeviceCodeEndpointFailure(t *testing.T) {
	isolateDeviceFlow(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	err := deviceLoginWithPollFloor(context.Background(), &strings.Builder{}, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("error = %v, want the HTTP status to be reported", err)
	}
}

func TestDeviceLoginRejectsIncompleteDeviceCodeResponse(t *testing.T) {
	isolateDeviceFlow(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"user_code":"ABCD"}`)
	}))

	if err := deviceLoginWithPollFloor(context.Background(), &strings.Builder{}, time.Millisecond); err == nil {
		t.Fatal("expected an incomplete device code response to be rejected")
	}
}

func TestLoginReusesGitHubCLIWithoutDeviceFlow(t *testing.T) {
	isolateDeviceFlow(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("device flow must not run when gh is authenticated: %s", r.URL.Path)
	}))
	oldCommand := commandOutput
	commandOutput = func(string, ...string) ([]byte, error) { return []byte("gh-token\n"), nil }
	t.Cleanup(func() { commandOutput = oldCommand })

	var out strings.Builder
	if err := Login(context.Background(), &out); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !strings.Contains(out.String(), "기존 GitHub CLI 인증") {
		t.Fatalf("output = %q, want the gh reuse message", out.String())
	}
}

func TestLoginFallsBackToDeviceFlowWithoutGitHubCLI(t *testing.T) {
	isolateDeviceFlow(t, deviceHandler(t, []string{`{"access_token":"gho_flow_token"}`}))
	oldCommand, oldStore := commandOutput, store
	commandOutput = func(string, ...string) ([]byte, error) { return nil, errors.New("gh not installed") }
	store = &memoryStore{}
	t.Cleanup(func() { commandOutput, store = oldCommand, oldStore })

	if err := loginWithPollFloor(context.Background(), &strings.Builder{}, time.Millisecond); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if got := store.(*memoryStore).token; got != "gho_flow_token" {
		t.Fatalf("stored token = %q, want gho_flow_token", got)
	}
}

func TestLogoutClearsStoredToken(t *testing.T) {
	oldStore := store
	store = &memoryStore{token: "gho_token"}
	t.Cleanup(func() { store = oldStore })

	if err := Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if got := store.(*memoryStore).token; got != "" {
		t.Fatalf("stored token = %q, want it cleared", got)
	}
}

func TestStatusReportsFirstDetectedSource(t *testing.T) {
	oldStore, oldCommand := store, commandOutput
	store = &memoryStore{}
	commandOutput = func(string, ...string) ([]byte, error) { return nil, errors.New("gh not installed") }
	t.Cleanup(func() { store, commandOutput = oldStore, oldCommand })
	t.Setenv("PPM_AUTH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	if _, err := Status(""); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("Status error = %v, want ErrNotAuthenticated", err)
	}
	if source, err := Status("config-token"); err != nil || source != "config.yaml auth_token" {
		t.Fatalf("Status() = (%q, %v), want the config source", source, err)
	}
}
