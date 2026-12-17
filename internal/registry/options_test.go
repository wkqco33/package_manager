package registry

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newReleaseServer serves a release with the platform asset plus the sidecar
// assets whose bodies are supplied, keyed by asset name.
func newReleaseServer(t *testing.T, bodies map[string]string) *httptest.Server {
	t.Helper()
	assetName := assetNameForCurrentPlatform()
	assets := []string{fmt.Sprintf(`{"id":1,"name":"%s","browser_download_url":"https://example.com/%s"}`, assetName, assetName)}
	bodiesByID := make(map[string]string, len(bodies))
	id := 2
	for name, body := range bodies {
		assets = append(assets, fmt.Sprintf(`{"id":%d,"name":"%s","browser_download_url":"https://example.com/%s"}`, id, name, name))
		bodiesByID[fmt.Sprintf("%d", id)] = body
		id++
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"tag_name":"v1.2.3","assets":[%s]}`, strings.Join(assets, ","))
		case r.URL.Path == "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		case strings.HasPrefix(r.URL.Path, "/repos/owner/repo/releases/assets/"):
			body, ok := bodiesByID[strings.TrimPrefix(r.URL.Path, "/repos/owner/repo/releases/assets/")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestNewGitHubRegistryCopiesSlices(t *testing.T) {
	mirrors := []string{"https://mirror.example.com"}
	owners := []string{"trusted"}
	registry := NewGitHubRegistry("token", "https://api.example.com", mirrors, owners, true, true, "pubkey")

	mirrors[0] = "https://mutated.example.com"
	owners[0] = "attacker"

	if registry.Mirrors[0] != "https://mirror.example.com" {
		t.Fatalf("mirrors slice aliased the caller: %v", registry.Mirrors)
	}
	if registry.TrustedOwners[0] != "trusted" {
		t.Fatalf("trusted owners slice aliased the caller: %v", registry.TrustedOwners)
	}
	if !registry.RequireChecksum || !registry.RequireSignature || registry.SignaturePublicKey != "pubkey" {
		t.Fatalf("verification options were not copied: %+v", registry)
	}
}

func TestIsTrustedOwner(t *testing.T) {
	tests := map[string]struct {
		trusted []string
		pkgName string
		want    bool
	}{
		"exact match":            {trusted: []string{"owner"}, pkgName: "owner/repo", want: true},
		"case insensitive":       {trusted: []string{"Owner"}, pkgName: "owner/repo", want: true},
		"surrounding spaces":     {trusted: []string{" owner "}, pkgName: "owner/repo", want: true},
		"different owner":        {trusted: []string{"other"}, pkgName: "owner/repo", want: false},
		"empty trust list":       {trusted: nil, pkgName: "owner/repo", want: false},
		"repo name is not owner": {trusted: []string{"repo"}, pkgName: "owner/repo", want: false},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			g := &GitHubRegistry{TrustedOwners: tc.trusted}
			if got := g.isTrustedOwner(tc.pkgName); got != tc.want {
				t.Fatalf("isTrustedOwner(%q) = %v, want %v", tc.pkgName, got, tc.want)
			}
		})
	}
}

func TestGetMetadataRejectsUntrustedOwner(t *testing.T) {
	g := &GitHubRegistry{URL: "https://api.example.com", TrustedOwners: []string{"trusted"}}

	_, err := g.GetMetadata("attacker/repo")
	if err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("GetMetadata error = %v, want an untrusted owner rejection", err)
	}
}

func TestGetMetadataRequiresChecksumAsset(t *testing.T) {
	server := newReleaseServer(t, nil)

	g := &GitHubRegistry{URL: server.URL, RequireChecksum: true}
	if _, err := g.GetMetadata("owner/repo"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("GetMetadata error = %v, want a missing checksum rejection", err)
	}

	// Without the requirement the install proceeds with an empty checksum.
	optional := &GitHubRegistry{URL: server.URL}
	p, err := optional.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}
	if p.Checksum != "" {
		t.Fatalf("checksum = %q, want empty when no sidecar exists", p.Checksum)
	}
}

func TestGetMetadataRequiresSignatureAsset(t *testing.T) {
	server := newReleaseServer(t, nil)

	g := &GitHubRegistry{URL: server.URL, RequireSignature: true}
	if _, err := g.GetMetadata("owner/repo"); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("GetMetadata error = %v, want a missing signature rejection", err)
	}
}

func TestGetMetadataReadsChecksumAndSignatureSidecars(t *testing.T) {
	assetName := assetNameForCurrentPlatform()
	signature := base64.StdEncoding.EncodeToString([]byte("signature-bytes"))
	server := newReleaseServer(t, map[string]string{
		assetName + ".sha256": strings.Repeat("a", 64) + "  " + assetName + "\n",
		assetName + ".sig":    signature + "\n",
	})

	g := &GitHubRegistry{URL: server.URL, RequireChecksum: true, RequireSignature: true, SignaturePublicKey: "pubkey"}
	p, err := g.GetMetadata("owner/repo")
	if err != nil {
		t.Fatalf("GetMetadata failed: %v", err)
	}
	if p.Checksum != strings.Repeat("a", 64) {
		t.Fatalf("checksum = %q, want the sidecar digest", p.Checksum)
	}
	if p.Signature != signature {
		t.Fatalf("signature = %q, want the normalized signature", p.Signature)
	}
	// The install step verifies against the package field, so the registry key
	// must be carried onto the resolved package.
	if p.SignaturePublicKey != "pubkey" {
		t.Fatalf("signature public key = %q, want pubkey", p.SignaturePublicKey)
	}
}

func TestFetchAssetChecksumRejectsMalformedDigest(t *testing.T) {
	assetName := "ppm-linux-amd64.tar.gz"
	assets := []ghAsset{{Id: 7, Name: assetName + ".sha256"}}

	for name, body := range map[string]string{
		"too short":  "abc123",
		"not hex":    strings.Repeat("z", 64),
		"empty body": "",
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, body)
			}))
			defer server.Close()

			g := &GitHubRegistry{URL: server.URL}
			if _, err := g.fetchAssetChecksum(server.URL, "owner/repo", assets, assetName); err == nil {
				t.Fatal("expected a malformed checksum sidecar to be rejected")
			}
		})
	}
}

func TestFetchAssetSignatureRejectsInvalidBase64(t *testing.T) {
	assetName := "ppm-linux-amd64.tar.gz"
	assets := []ghAsset{{Id: 8, Name: assetName + ".sig"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not base64 !!")
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	if _, err := g.fetchAssetSignature(server.URL, "owner/repo", assets, assetName); err == nil {
		t.Fatal("expected an invalid base64 signature to be rejected")
	}
}

func TestReadBoundedPageRejectsOversizedResponse(t *testing.T) {
	if _, err := readBoundedPage(strings.NewReader(strings.Repeat("a", maxReleasePageBytes+1))); err == nil {
		t.Fatal("expected an oversized release page to be rejected")
	}
	if data, err := readBoundedPage(strings.NewReader("<html></html>")); err != nil || string(data) != "<html></html>" {
		t.Fatalf("readBoundedPage() = %q, %v", data, err)
	}
}

// newTaggedReleaseServer serves /releases?per_page=100 with the supplied tags and
// /releases/tags/{tag} with a release containing the platform asset.
func newTaggedReleaseServer(t *testing.T, tags []string) *httptest.Server {
	t.Helper()
	assetName := assetNameForCurrentPlatform()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/owner/repo/releases":
			w.Header().Set("Content-Type", "application/json")
			entries := make([]string, 0, len(tags))
			for _, tag := range tags {
				entries = append(entries, fmt.Sprintf(`{"tag_name":"%s"}`, tag))
			}
			fmt.Fprintf(w, "[%s]", strings.Join(entries, ","))
		case strings.HasPrefix(r.URL.Path, "/repos/owner/repo/releases/tags/"):
			tag := strings.TrimPrefix(r.URL.Path, "/repos/owner/repo/releases/tags/")
			found := false
			for _, candidate := range tags {
				if candidate == tag {
					found = true
				}
			}
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"tag_name":"%s","assets":[{"id":1,"name":"%s","browser_download_url":"https://example.com/%s"}]}`, tag, assetName, assetName)
		case r.URL.Path == "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestGetMetadataAtReturnsPinnedRelease(t *testing.T) {
	server := newTaggedReleaseServer(t, []string{"v1.0.0", "v0.9.0"})
	g := &GitHubRegistry{URL: server.URL}

	p, err := g.GetMetadataAt("owner/repo", "v0.9.0")
	if err != nil {
		t.Fatalf("GetMetadataAt failed: %v", err)
	}
	if p.Version != "v0.9.0" {
		t.Fatalf("version = %q, want v0.9.0", p.Version)
	}
	if p.Source == "" {
		t.Fatal("source asset was not resolved for the pinned release")
	}
}

func TestGetMetadataAtReportsMissingTag(t *testing.T) {
	server := newTaggedReleaseServer(t, []string{"v1.0.0"})
	g := &GitHubRegistry{URL: server.URL}

	if _, err := g.GetMetadataAt("owner/repo", "v9.9.9"); err == nil {
		t.Fatal("expected a missing release tag to be reported")
	}
}

func TestGetMetadataMatchingPicksHighestSatisfyingRelease(t *testing.T) {
	server := newTaggedReleaseServer(t, []string{"v0.3.0", "v0.2.9", "v0.2.1"})
	g := &GitHubRegistry{URL: server.URL}

	p, err := g.GetMetadataMatching("owner/repo", "^0.2.0")
	if err != nil {
		t.Fatalf("GetMetadataMatching failed: %v", err)
	}
	if p.Version != "v0.2.9" {
		t.Fatalf("version = %q, want the highest release matching ^0.2.0", p.Version)
	}
}

func TestGetMetadataMatchingRejectsWhenNoReleaseSatisfies(t *testing.T) {
	server := newTaggedReleaseServer(t, []string{"v0.3.0"})
	g := &GitHubRegistry{URL: server.URL}

	if _, err := g.GetMetadataMatching("owner/repo", "^0.2.0"); err == nil {
		t.Fatal("expected an unsatisfiable constraint to be reported")
	}
}

func TestGetMetadataMatchingFallsBackWhenReleaseListUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			assetName := assetNameForCurrentPlatform()
			fmt.Fprintf(w, `{"tag_name":"v0.2.5","assets":[{"id":1,"name":"%s","browser_download_url":"https://example.com/%s"}]}`, assetName, assetName)
		case "/repos/owner/repo/contents/ppm.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	g := &GitHubRegistry{URL: server.URL}
	p, err := g.GetMetadataMatching("owner/repo", "^0.2.0")
	if err != nil {
		t.Fatalf("GetMetadataMatching failed: %v", err)
	}
	if p.Version != "v0.2.5" {
		t.Fatalf("version = %q, want the latest release from the fallback path", p.Version)
	}
}
