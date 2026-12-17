package registry

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/pkg"
)

func TestGitHubRegistry_GetMetadata(t *testing.T) {
	// Mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/owner/repo/releases/latest" {
			w.Header().Set("Content-Type", "application/json")
			// Dynamically build an asset name matching the current runtime environment
			assetName := fmt.Sprintf("ppm-v1.2.3-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
			fmt.Fprintf(w, `{
				"tag_name": "v1.2.3",
				"tarball_url": "https://example.com/source.tar.gz",
				"assets": [
					{
						"id": 1,
						"name": "%s",
						"browser_download_url": "https://example.com/%s"
					}
				]
			}`, assetName, assetName)
			return
		}
		if r.URL.Path == "/repos/owner/repo/contents/ppm.json" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintln(w, `{"description": "A test package", "author": "Tester", "homepage": "https://test.com"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	g := &GitHubRegistry{
		URL: server.URL,
	}

	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}

	if p.Version != "v1.2.3" {
		t.Errorf("Expected version v1.2.3, got %s", p.Version)
	}
	if p.Source != "https://example.com/"+assetNameForCurrentPlatform() {
		t.Errorf("Expected asset source to be selected, got %s", p.Source)
	}
	if p.Description != "A test package" {
		t.Errorf("Expected description 'A test package', got %s", p.Description)
	}
	if p.Author != "Tester" {
		t.Errorf("Expected author 'Tester', got %s", p.Author)
	}
}

func TestGitHubRegistry_GetMetadataRejectsInvalidPackageName(t *testing.T) {
	g := &GitHubRegistry{}
	for _, name := range []string{"cpp_generator", "/repo", "owner/", "owner/repo/extra"} {
		t.Run(name, func(t *testing.T) {
			if _, err := g.GetMetadata(name); err == nil || !strings.Contains(err.Error(), "owner/repo") {
				t.Fatalf("expected owner/repo validation error, got %v", err)
			}
		})
	}
}

func TestGitHubRegistry_GetMetadataFallsBackToLatestTag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/owner/repo/tags":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintln(w, `[{"name":"v1.2.4","tarball_url":"https://example.com/source-v1.2.4.tar.gz"}]`)
		case "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}

	if p.Version != "v1.2.4" {
		t.Errorf("Expected version v1.2.4, got %s", p.Version)
	}
	if p.Source != "https://example.com/source-v1.2.4.tar.gz" {
		t.Errorf("Expected source tarball fallback, got %s", p.Source)
	}
	if p.AssetID != 0 {
		t.Errorf("Expected no asset ID for tag fallback, got %d", p.AssetID)
	}
}

func TestGitHubRegistry_GetMetadataRecoversAssetsMissingFromAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			if r.Header.Get("Accept") != "" {
				fmt.Fprint(w, `{"tag_name":"v1.2.5","tarball_url":"https://example.com/source.tar.gz","assets":[]}`)
				return
			}
			http.Redirect(w, r, "/owner/repo/releases/tag/v1.2.5", http.StatusFound)
		case "/owner/repo/releases/latest":
			http.Redirect(w, r, "/owner/repo/releases/tag/v1.2.5", http.StatusFound)
		case "/owner/repo/releases/tag/v1.2.5":
			assetName := fmt.Sprintf("repo_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
			fmt.Fprintf(w, `<a href="/owner/repo/releases/download/v1.2.5/%s">%s</a>`, assetName, assetName)
		case "/repos/owner/repo/contents/ppm.json":
			fmt.Fprint(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}

	want := fmt.Sprintf("%s/owner/repo/releases/download/v1.2.5/repo_%s_%s.tar.gz", server.URL, runtime.GOOS, runtime.GOARCH)
	if p.Source != want {
		t.Fatalf("expected web release asset %q, got %q", want, p.Source)
	}
}

func TestGitHubRegistry_GetMetadataFallsBackToPublicGitHubAPI(t *testing.T) {
	originalPublicURL := publicGitHubAPIURL
	defer func() { publicGitHubAPIURL = originalPublicURL }()

	privateRegistry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer privateRegistry.Close()

	publicRegistry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"tag_name":"v2.0.0","tarball_url":"https://example.com/v2.tar.gz","assets":[]}`)
		case "/repos/owner/repo/contents/ppm.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintln(w, `{"description":"fallback package","author":"Tester"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer publicRegistry.Close()

	publicGitHubAPIURL = publicRegistry.URL

	g := &GitHubRegistry{URL: privateRegistry.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}

	if p.Version != "v2.0.0" {
		t.Errorf("Expected version v2.0.0, got %s", p.Version)
	}
	if p.Source != "https://example.com/v2.tar.gz" {
		t.Errorf("Expected fallback tarball source, got %s", p.Source)
	}
	if p.Description != "fallback package" {
		t.Errorf("Expected fallback metadata description, got %s", p.Description)
	}
}

func TestGitHubRegistry_GetMetadataReturnsClearNotFoundError(t *testing.T) {
	originalPublicURL := publicGitHubAPIURL
	defer func() { publicGitHubAPIURL = originalPublicURL }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	publicGitHubAPIURL = server.URL

	g := &GitHubRegistry{URL: server.URL}
	_, err := g.GetMetadata("owner/typo-repo")
	if err == nil {
		t.Fatal("Expected GetMetadata to fail")
	}

	if got := err.Error(); got == "" || !containsAll(got, "owner/typo-repo", "spelling", "registry_url") {
		t.Fatalf("Expected helpful not found error, got %q", got)
	}
}

func assetNameForCurrentPlatform() string {
	return fmt.Sprintf("ppm-v1.2.3-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
}

func containsAll(s string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(s, part) {
			return false
		}
	}
	return true
}

func TestGitHubRegistry_DownloadSource(t *testing.T) {
	// Mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "mock content")
	}))
	defer server.Close()

	g := &GitHubRegistry{}
	p := &pkg.Package{
		Source: server.URL,
	}

	body, _, err := g.DownloadSource(p)
	if err != nil {
		t.Fatalf("DownloadSource failed: %v", err)
	}
	defer body.Close()

	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	if string(content) != "mock content" {
		t.Errorf("Content mismatch: got %s, want mock content", string(content))
	}
}

func TestGitHubRegistry_DownloadSourcePrefersBrowserDownloadURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/download/v1.0.0/tool-linux-amd64" {
			t.Fatalf("Unexpected path: %s", r.URL.Path)
		}
		// A public asset URL must return actual binary bytes even without a token.
		w.Header().Set("Content-Type", "application/octet-stream")
		fmt.Fprint(w, "ELF binary content")
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: "https://api.github.com"}
	p := &pkg.Package{
		Name:    "owner/repo",
		Source:  server.URL + "/releases/download/v1.0.0/tool-linux-amd64",
		AssetID: 99,
	}

	body, _, err := g.DownloadSource(p)
	if err != nil {
		t.Fatalf("DownloadSource failed: %v", err)
	}
	defer body.Close()

	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	if string(content) != "ELF binary content" {
		t.Errorf("Content mismatch: got %q", content)
	}
}

func TestGitHubRegistry_DownloadSourceUsesResolvedRegistryURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/repo/releases/assets/99" {
			t.Fatalf("Unexpected path: %s", r.URL.Path)
		}
		fmt.Fprint(w, "asset content")
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: "https://custom.example.com"}
	p := &pkg.Package{
		Name:        "owner/repo",
		AssetID:     99,
		RegistryURL: server.URL,
	}

	body, _, err := g.DownloadSource(p)
	if err != nil {
		t.Fatalf("DownloadSource failed: %v", err)
	}
	defer body.Close()

	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("ReadAll failed: %v", err)
	}
	if string(content) != "asset content" {
		t.Errorf("Content mismatch: got %s, want asset content", string(content))
	}
}

// TestGitHubRegistry_GetMetadataRetriesWithoutTokenOnAuthRejection verifies that
// public repositories can still be downloaded by retrying without a token when an
// invalid or expired token is configured.
func TestGitHubRegistry_GetMetadataRetriesWithoutTokenOnAuthRejection(t *testing.T) {
	var authedRequests, anonymousRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authedRequests++
			// Return 401 like GitHub does for an invalid token.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		anonymousRequests++
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"tag_name":"v1.0.0","tarball_url":"https://example.com/source.tar.gz","assets":[]}`)
		case "/repos/owner/repo/contents/ppm.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintln(w, `{"description":"public package","author":"Tester"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL, Token: "stale-or-invalid-token"}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed with stale token: %v", err)
	}
	if p.Version != "v1.0.0" {
		t.Errorf("Expected version v1.0.0, got %s", p.Version)
	}
	if !p.SourceFallback {
		t.Error("Expected source tarball fallback to be marked explicitly")
	}
	if authedRequests == 0 {
		t.Error("Expected at least one authenticated request before the anonymous retry")
	}
	if anonymousRequests == 0 {
		t.Error("Expected an anonymous retry for the public repository")
	}
}

func TestGitHubRegistry_GetMetadataFallsBackToPublicReleasePageOnRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.WriteHeader(http.StatusForbidden)
		case "/owner/repo/releases/latest":
			http.Redirect(w, r, "/owner/repo/releases/tag/v2.1.0", http.StatusFound)
		case "/owner/repo/releases/tag/v2.1.0":
			// Like the latest releases page, the body contains no asset links.
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<div data-testid="release-body">release</div>`)
		case "/owner/repo/releases/expanded_assets/v2.1.0":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<a href="/owner/repo/releases/download/v2.1.0/ppm-%s-%s.tar.gz">asset</a>`, runtime.GOOS, runtime.GOARCH)
		case "/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed through release page fallback: %v", err)
	}
	if p.Version != "v2.1.0" {
		t.Errorf("Version = %q, want v2.1.0", p.Version)
	}
	if !strings.Contains(p.Source, "/releases/download/v2.1.0/") {
		t.Errorf("Source = %q, want a release asset URL", p.Source)
	}
	if p.SourceFallback {
		t.Error("Expected expanded release asset to avoid source fallback")
	}
}

// TestGitHubRegistry_GetMetadataKeepsAuthFailureForPrivateRepo verifies that a private
// repository still fails without a token, preserving the auth failure.
func TestGitHubRegistry_GetMetadataKeepsAuthFailureForPrivateRepo(t *testing.T) {
	originalPublicURL := publicGitHubAPIURL
	defer func() { publicGitHubAPIURL = originalPublicURL }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A private repository always returns 404 regardless of the token.
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	publicGitHubAPIURL = server.URL

	g := &GitHubRegistry{URL: server.URL, Token: "valid-token"}
	_, err := g.GetMetadata("owner/private-repo")
	if err == nil {
		t.Fatal("Expected GetMetadata to fail for a private repository")
	}
}

// TestGitHubRegistry_GetMetadataRecordsAssetDiagnostics verifies that when no asset
// matches the current platform and it falls back to the source tarball, the detected
// platform and the list of installable release assets are recorded together.
func TestGitHubRegistry_GetMetadataRecordsAssetDiagnostics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{
				"tag_name": "v0.2.0",
				"tarball_url": "https://example.com/source.tar.gz",
				"assets": [
					{"id": 1, "name": "tool_plan9_mips.tar.gz", "browser_download_url": "https://example.com/tool_plan9_mips.tar.gz"},
					{"id": 2, "name": "tool_plan9_mips.tar.gz.sha256", "browser_download_url": "https://example.com/tool_plan9_mips.tar.gz.sha256"},
					{"id": 3, "name": "tool_js_wasm.zip", "browser_download_url": "https://example.com/tool_js_wasm.zip"}
				]
			}`)
		case "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}
	if !p.SourceFallback {
		t.Fatal("expected a source tarball fallback")
	}
	if p.AssetDiagnostics == nil {
		t.Fatal("expected asset diagnostics to explain why the asset was rejected")
	}
	if want := runtime.GOOS + "/" + runtime.GOARCH; p.AssetDiagnostics.Platform != want {
		t.Errorf("Platform = %q, want %q", p.AssetDiagnostics.Platform, want)
	}
	want := []string{"tool_js_wasm.zip", "tool_plan9_mips.tar.gz"}
	got := p.AssetDiagnostics.Available
	if len(got) != len(want) {
		t.Fatalf("Available = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Available = %v, want %v", got, want)
		}
	}
}

// The normal install path that finds a platform asset must not record diagnostics.
func TestGitHubRegistry_GetMetadataOmitsAssetDiagnosticsOnSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			assetName := fmt.Sprintf("tool_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
			fmt.Fprintf(w, `{
				"tag_name": "v1.0.0",
				"tarball_url": "https://example.com/source.tar.gz",
				"assets": [{"id": 1, "name": "%s", "browser_download_url": "https://example.com/%s"}]
			}`, assetName, assetName)
		case "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}
	if p.SourceFallback {
		t.Fatal("expected a release asset to be selected")
	}
	if p.AssetDiagnostics != nil {
		t.Errorf("AssetDiagnostics = %+v, want nil", p.AssetDiagnostics)
	}
}
