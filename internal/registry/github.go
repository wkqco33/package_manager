package registry

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// GitHubRegistry implements pkg.RegistryFetcher for GitHub.
type GitHubRegistry struct {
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

var publicGitHubAPIURL = "https://api.github.com"

var errLatestReleaseNotFound = errors.New("github latest release not found")
var errRepositoryNotFound = errors.New("github repository not found")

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
	req, err := g.newRequest(method, url, acceptHeader)
	if err != nil {
		return nil, err
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && g.Token != "" {
		resp.Body.Close()
		req, err = g.newRequest(method, url, acceptHeader)
		if err != nil {
			return nil, err
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		req.Header.Del("Authorization")
		return client.Do(req)
	}
	return resp, nil
}
