package registry

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// GitHubRegistry implements pkg.RegistryFetcher for GitHub.
type GitHubRegistry struct {
	// RetryBaseDelay overrides the first retry backoff step. Zero uses the default.
	RetryBaseDelay     time.Duration
	Token              string
	URL                string // default: https://api.github.com
	Mirrors            []string
	TrustedOwners      []string
	RequireChecksum    bool
	RequireSignature   bool
	SignaturePublicKey string
}

// NewGitHubRegistry creates a registry client with the primary URL and optional mirrors.
func NewGitHubRegistry(token, primary string, mirrors, trustedOwners []string, requireChecksum, requireSignature bool, publicKey string) *GitHubRegistry {
	return &GitHubRegistry{Token: token, URL: primary, Mirrors: append([]string(nil), mirrors...), TrustedOwners: append([]string(nil), trustedOwners...), RequireChecksum: requireChecksum, RequireSignature: requireSignature, SignaturePublicKey: publicKey}
}

// Verify that GitHubRegistry implements pkg.RegistryFetcher.
var _ pkg.RegistryFetcher = (*GitHubRegistry)(nil)

var apiHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
}

var downloadHTTPClient = &http.Client{
	Timeout: 10 * time.Minute,
}

const downloadMaxAttempts = 3

// apiMaxAttempts bounds retries for transient API failures.
const apiMaxAttempts = 3

// apiMaxRetryDelay caps a single retry wait so a bad Retry-After cannot hang the CLI.
const apiMaxRetryDelay = 30 * time.Second

// defaultAPIRetryBaseDelay is the first backoff step for retryable API failures.
const defaultAPIRetryBaseDelay = 500 * time.Millisecond

var publicGitHubAPIURL = "https://api.github.com"

var errLatestReleaseNotFound = errors.New("github latest release not found")
var errRepositoryNotFound = errors.New("github repository not found")
var errReleaseTagNotFound = errors.New("github release tag not found")

func (g *GitHubRegistry) apiBaseCandidates() []string {
	candidates := make([]string, 0, len(g.Mirrors)+2)
	add := func(value string) {
		value = strings.TrimRight(value, "/")
		if value == "" {
			return
		}
		for _, existing := range candidates {
			if existing == value {
				return
			}
		}
		candidates = append(candidates, value)
	}
	add(g.URL)
	for _, mirror := range g.Mirrors {
		add(mirror)
	}
	add(publicGitHubAPIURL)
	return candidates
}

func (g *GitHubRegistry) newRequest(method, url, acceptHeader string) (*http.Request, error) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeNetwork, err, "failed to create http request")
	}
	if acceptHeader != "" {
		req.Header.Set("Accept", acceptHeader)
	}
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	return req, nil
}

// doRequest performs an HTTP request, and when an auth token is set and the server
// rejects it with 401/403, retries once without the token. This lets public repositories
// be downloaded without a key even when an invalid or expired token is configured.
// Private repositories still fail without a token, so existing behavior is preserved.
// extraHeaders are additional headers to set on the request (e.g. Range).
func (g *GitHubRegistry) doRequest(method, url, acceptHeader string, extraHeaders map[string]string, client *http.Client) (*http.Response, error) {
	resp, err := g.sendRequest(method, url, acceptHeader, extraHeaders, client, true)
	if err != nil {
		return nil, err
	}
	if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && g.Token != "" {
		resp.Body.Close()
		return g.sendRequest(method, url, acceptHeader, extraHeaders, client, false)
	}
	return resp, nil
}

// sendRequest performs one API call and retries 429/5xx responses with bounded
// backoff so a transient rate limit or gateway error does not fail the command.
func (g *GitHubRegistry) sendRequest(method, url, acceptHeader string, extraHeaders map[string]string, client *http.Client, withToken bool) (*http.Response, error) {
	// Asset downloads retry around doRequest already, so the inner loop stays off
	// for them to avoid multiplicative attempts and long Retry-After stalls.
	attempts := apiMaxAttempts
	if client == downloadHTTPClient {
		attempts = 1
	}
	for attempt := 0; ; attempt++ {
		req, err := g.newRequest(method, url, acceptHeader)
		if err != nil {
			return nil, err
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		if !withToken {
			req.Header.Del("Authorization")
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if !retryableStatus(resp.StatusCode) || attempt >= attempts-1 {
			return resp, nil
		}
		delay := g.apiRetryDelay(resp, attempt)
		resp.Body.Close()
		time.Sleep(delay)
	}
}

// retryableStatus reports whether an API status is worth retrying.
func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

// retryBaseDelay returns the configured first backoff step.
func (g *GitHubRegistry) retryBaseDelay() time.Duration {
	if g.RetryBaseDelay > 0 {
		return g.RetryBaseDelay
	}
	return defaultAPIRetryBaseDelay
}

// apiRetryDelay prefers the server Retry-After hint and otherwise backs off
// exponentially from the client's retry base delay, capped at apiMaxRetryDelay.
func (g *GitHubRegistry) apiRetryDelay(resp *http.Response, attempt int) time.Duration {
	if value := strings.TrimSpace(resp.Header.Get("Retry-After")); value != "" {
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			delay := time.Duration(seconds) * time.Second
			if delay > apiMaxRetryDelay {
				return apiMaxRetryDelay
			}
			return delay
		}
	}
	delay := g.retryBaseDelay() << attempt
	if delay > apiMaxRetryDelay {
		return apiMaxRetryDelay
	}
	return delay
}
