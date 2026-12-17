package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/version"
)

// GitHubRegistry also resolves pinned versions and dependency constraints.
var (
	_ pkg.VersionedMetadataFetcher  = (*GitHubRegistry)(nil)
	_ pkg.ConstraintMetadataFetcher = (*GitHubRegistry)(nil)
)

type ghAsset struct {
	Id                 int64  `json:"id"`
	Name               string `json:"name"`
	BrowserDownloadUrl string `json:"browser_download_url"`
}

type ghRelease struct {
	TagName    string    `json:"tag_name"`
	Name       string    `json:"name"`
	Body       string    `json:"body"`
	TarballUrl string    `json:"tarball_url"`
	Assets     []ghAsset `json:"assets"`
}

type ghTag struct {
	Name       string `json:"name"`
	TarballUrl string `json:"tarball_url"`
}

type SearchResult struct {
	Name        string `json:"full_name"`
	Description string `json:"description"`
	URL         string `json:"html_url"`
}

type searchResponse struct {
	Items []SearchResult `json:"items"`
}

// Search searches repositories visible to the configured GitHub account.
func (g *GitHubRegistry) Search(query string) ([]SearchResult, error) {
	base := strings.TrimRight(g.URL, "/")
	if base == "" {
		base = publicGitHubAPIURL
	}
	searchURL := fmt.Sprintf("%s/search/repositories?q=%s&per_page=30", base, url.QueryEscape(query))
	resp, err := g.doRequest("GET", searchURL, "application/vnd.github+json", nil, apiHTTPClient)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeNetwork, err, "repository search failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, apperr.New(apperr.CodeRegistry, "repository search failed: HTTP %d", resp.StatusCode)
	}
	var result searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, apperr.Wrap(apperr.CodeRegistry, err, "invalid search response")
	}
	return result.Items, nil
}

// validatePackageRef checks the owner/repo shape and the trusted owner list.
func (g *GitHubRegistry) validatePackageRef(pkgName string) error {
	parts := strings.Split(pkgName, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return apperr.New(apperr.CodeInvalidInput, "package name must use the owner/repo format: %s", pkgName)
	}
	if len(g.TrustedOwners) > 0 && !g.isTrustedOwner(pkgName) {
		return apperr.New(apperr.CodeRegistry, "repository owner for %s is not trusted", pkgName)
	}
	return nil
}

// GetMetadata fetches the latest release metadata for a GitHub repository.
func (g *GitHubRegistry) GetMetadata(pkgName string) (*pkg.Package, error) {
	if err := g.validatePackageRef(pkgName); err != nil {
		return nil, err
	}
	baseURL, rel, err := g.resolveReleaseMetadata(pkgName)
	if err != nil {
		return nil, err
	}
	return g.buildPackage(pkgName, baseURL, rel, true)
}

// GetMetadataAt fetches the metadata of a specific release tag. An empty version
// falls back to the latest release.
func (g *GitHubRegistry) GetMetadataAt(pkgName, versionTag string) (*pkg.Package, error) {
	if versionTag == "" {
		return g.GetMetadata(pkgName)
	}
	if err := g.validatePackageRef(pkgName); err != nil {
		return nil, err
	}
	var lastErr error
	for _, baseURL := range g.apiBaseCandidates() {
		apiURL := fmt.Sprintf("%s/repos/%s/releases/tags/%s", baseURL, pkgName, url.PathEscape(versionTag))
		rel, err := g.fetchReleaseByTag(pkgName, apiURL)
		if err != nil {
			lastErr = err
			if errors.Is(err, errReleaseTagNotFound) {
				continue
			}
			return nil, err
		}
		if rel.TagName == "" {
			rel.TagName = versionTag
		}
		return g.buildPackage(pkgName, baseURL, rel, false)
	}
	if lastErr == nil {
		lastErr = errReleaseTagNotFound
	}
	return nil, apperr.Wrap(apperr.CodeRegistry, lastErr, "release %s was not found for %s", versionTag, pkgName)
}

// GetMetadataMatching selects the highest release satisfying the constraint so a
// dependency constraint does not fail just because the latest release is newer.
// When the release list is unavailable it falls back to the latest release and
// lets the caller validate the constraint.
func (g *GitHubRegistry) GetMetadataMatching(pkgName, constraint string) (*pkg.Package, error) {
	if err := g.validatePackageRef(pkgName); err != nil {
		return nil, err
	}
	tags, err := g.fetchReleaseTags(pkgName)
	if err != nil {
		return g.GetMetadata(pkgName)
	}
	best := ""
	for _, tag := range tags {
		if !version.Satisfies(tag, constraint) {
			continue
		}
		if best == "" || version.Compare(tag, best) > 0 {
			best = tag
		}
	}
	if best == "" {
		return nil, apperr.New(apperr.CodeRegistry, "%s has no release matching %q", pkgName, constraint)
	}
	return g.GetMetadataAt(pkgName, best)
}

// buildPackage resolves the platform asset, sidecars and manifest data of a release.
func (g *GitHubRegistry) buildPackage(pkgName, baseURL string, rel ghRelease, allowWebFallback bool) (*pkg.Package, error) {
	p := &pkg.Package{
		Name:         pkgName,
		Version:      rel.TagName,
		RegistryURL:  baseURL,
		ReleaseNotes: rel.Body,
	}
	if rel.TagName == "" {
		return nil, apperr.New(apperr.CodeRegistry, "failed to determine a version for %s", pkgName)
	}
	// Find the best asset for the current platform.
	bestAsset := g.findBestAsset(rel.Assets)
	diagnosticAssets := rel.Assets
	if bestAsset == nil && len(rel.Assets) == 0 && allowWebFallback {
		// Some GitHub API responses/mirrors omit release assets. In that case,
		// re-check the public release page before choosing the source tarball.
		if webRel, webErr := g.fetchLatestReleaseFromWeb(pkgName, baseURL+"/repos/"+pkgName+"/releases/latest"); webErr == nil {
			diagnosticAssets = webRel.Assets
			bestAsset = g.findBestAsset(webRel.Assets)
		}
	}
	if bestAsset != nil {
		p.Source = bestAsset.BrowserDownloadUrl
		p.AssetID = bestAsset.Id
		if checksum, checksumErr := g.fetchAssetChecksum(baseURL, pkgName, rel.Assets, bestAsset.Name); checksumErr == nil {
			p.Checksum = checksum
		} else if g.RequireChecksum {
			return nil, apperr.Wrap(apperr.CodeRegistry, checksumErr, "required checksum asset is unavailable")
		}
		if signature, signatureErr := g.fetchAssetSignature(baseURL, pkgName, rel.Assets, bestAsset.Name); signatureErr == nil {
			p.Signature = signature
			// The install step verifies against the package field, so the
			// configured key must travel with the selected asset.
			p.SignaturePublicKey = g.SignaturePublicKey
		} else if g.RequireSignature {
			return nil, apperr.Wrap(apperr.CodeRegistry, signatureErr, "required signature asset is unavailable")
		}
	} else if rel.TarballUrl != "" {
		p.Source = rel.TarballUrl
		p.SourceFallback = true
		// Record the detected platform and release asset list so the install
		// step can explain why the source fallback was rejected.
		p.AssetDiagnostics = newAssetDiagnostics(diagnosticAssets)
	} else {
		return nil, apperr.New(apperr.CodeRegistry, "현재 플랫폼(%s/%s)에 맞는 바이너리 에셋이나 소스 아카이브를 찾을 수 없습니다.", runtime.GOOS, runtime.GOARCH)
	}
	meta := g.fetchPPMMetadata(baseURL, pkgName)
	p.Description = meta.Description
	p.Author = meta.Author
	p.Homepage = meta.Homepage
	p.BinName = meta.BinName
	p.Dependencies = meta.Dependencies
	p.DependencyConstraints = meta.DependencyConstraints
	return p, nil
}

// fetchReleaseByTag reads a single release by tag name.
func (g *GitHubRegistry) fetchReleaseByTag(pkgName, apiURL string) (ghRelease, error) {
	resp, err := g.doRequest("GET", apiURL, "application/vnd.github.v3+json", nil, apiHTTPClient)
	if err != nil {
		return ghRelease{}, apperr.Wrap(apperr.CodeNetwork, err, "failed to execute github api request")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, errReleaseTagNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return ghRelease{}, apperr.New(apperr.CodeRegistry, "failed to get release %s for %s: HTTP %d", apiURL, pkgName, resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return ghRelease{}, apperr.Wrap(apperr.CodeRegistry, err, "failed to decode github release metadata")
	}
	return rel, nil
}

// fetchReleaseTags lists the release tags of a repository (first page only).
func (g *GitHubRegistry) fetchReleaseTags(pkgName string) ([]string, error) {
	var lastErr error
	for _, baseURL := range g.apiBaseCandidates() {
		apiURL := fmt.Sprintf("%s/repos/%s/releases?per_page=100", baseURL, pkgName)
		resp, err := g.doRequest("GET", apiURL, "application/vnd.github.v3+json", nil, apiHTTPClient)
		if err != nil {
			lastErr = err
			continue
		}
		var releases []ghRelease
		decodeErr := json.NewDecoder(resp.Body).Decode(&releases)
		status := resp.StatusCode
		resp.Body.Close()
		if status != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", status)
			continue
		}
		if decodeErr != nil {
			lastErr = decodeErr
			continue
		}
		tags := make([]string, 0, len(releases))
		for _, rel := range releases {
			if rel.TagName != "" {
				tags = append(tags, rel.TagName)
			}
		}
		if len(tags) == 0 {
			lastErr = errReleaseTagNotFound
			continue
		}
		return tags, nil
	}
	if lastErr == nil {
		lastErr = errReleaseTagNotFound
	}
	return nil, lastErr
}

func (g *GitHubRegistry) resolveReleaseMetadata(pkgName string) (string, ghRelease, error) {
	for _, baseURL := range g.apiBaseCandidates() {
		apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", baseURL, pkgName)
		rel, err := g.fetchLatestRelease(pkgName, apiURL)
		if err == nil {
			return baseURL, rel, nil
		}
		if !errors.Is(err, errLatestReleaseNotFound) {
			return "", ghRelease{}, err
		}
		tag, tagErr := g.fetchLatestTag(pkgName, baseURL)
		if tagErr == nil {
			return baseURL, ghRelease{
				TagName:    tag.Name,
				TarballUrl: tag.TarballUrl,
			}, nil
		}
		if errors.Is(tagErr, errRepositoryNotFound) {
			continue
		}
		return "", ghRelease{}, tagErr
	}
	return "", ghRelease{}, apperr.New(apperr.CodeRegistry, "repository %s was not found. Check the owner/repo spelling, auth_token, and registry_url.", pkgName)
}

func (g *GitHubRegistry) fetchPPMMetadata(baseURL, pkgName string) ppmMeta {
	contentURL := fmt.Sprintf("%s/repos/%s/contents/ppm.json", baseURL, pkgName)
	resp, err := g.doRequest("GET", contentURL, "application/vnd.github.v3.raw", nil, apiHTTPClient)
	if err != nil {
		return ppmMeta{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ppmMeta{}
	}
	var meta ppmMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return ppmMeta{}
	}
	return meta
}

func (g *GitHubRegistry) fetchLatestRelease(pkgName, apiURL string) (ghRelease, error) {
	resp, err := g.doRequest("GET", apiURL, "application/vnd.github.v3+json", nil, apiHTTPClient)
	if err != nil {
		return ghRelease{}, apperr.Wrap(apperr.CodeNetwork, err, "failed to execute github api request")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ghRelease{}, errLatestReleaseNotFound
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden {
			if rel, webErr := g.fetchLatestReleaseFromWeb(pkgName, apiURL); webErr == nil {
				return rel, nil
			}
		}
		return ghRelease{}, apperr.New(apperr.CodeRegistry, "failed to get release info for %s: HTTP %d", pkgName, resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return ghRelease{}, apperr.Wrap(apperr.CodeRegistry, err, "failed to decode github release metadata")
	}
	return rel, nil
}

// fetchLatestReleaseFromWeb avoids the unauthenticated REST API rate limit. The
// public release page is still available without a GitHub token and contains
// links to the release assets.
func (g *GitHubRegistry) fetchLatestReleaseFromWeb(pkgName, apiURL string) (ghRelease, error) {
	webBase, err := githubWebBaseURL(apiURL)
	if err != nil {
		return ghRelease{}, err
	}
	pageURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(webBase, "/"), pkgName)
	req, err := http.NewRequest(http.MethodGet, pageURL, nil)
	if err != nil {
		return ghRelease{}, err
	}
	resp, err := apiHTTPClient.Do(req)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Request == nil {
		return ghRelease{}, fmt.Errorf("public release page returned HTTP %d", resp.StatusCode)
	}
	tag := releaseTagFromURL(resp.Request.URL)
	if tag == "" {
		return ghRelease{}, errLatestReleaseNotFound
	}
	data, err := readBoundedPage(resp.Body)
	if err != nil {
		return ghRelease{}, err
	}
	rel := ghRelease{TagName: tag}
	rel.Assets = parseReleaseAssets(data, resp.Request.URL)
	// Recent GitHub releases pages do not render asset links directly in the body,
	// but serve them separately from the expanded_assets endpoint. Even when the
	// REST API is rate limited, this page is accessible without authentication, so
	// it must be checked.
	if len(rel.Assets) == 0 {
		expandedURL := fmt.Sprintf("%s/%s/releases/expanded_assets/%s", strings.TrimRight(webBase, "/"), pkgName, url.PathEscape(tag))
		if expandedReq, requestErr := http.NewRequest(http.MethodGet, expandedURL, nil); requestErr == nil {
			if expandedResp, fetchErr := apiHTTPClient.Do(expandedReq); fetchErr == nil {
				if expandedResp.StatusCode == http.StatusOK {
					expandedData, readErr := readBoundedPage(expandedResp.Body)
					if readErr == nil {
						rel.Assets = parseReleaseAssets(expandedData, expandedResp.Request.URL)
					}
				}
				expandedResp.Body.Close()
			}
		}
	}
	if len(rel.Assets) == 0 {
		rel.TarballUrl = fmt.Sprintf("https://codeload.github.com/%s/tar.gz/refs/tags/%s", pkgName, url.PathEscape(tag))
	}
	return rel, nil
}

var releaseAssetLinkPattern = regexp.MustCompile(`href=["']([^"']+/releases/download/[^"']+)["']`)

// maxReleasePageBytes bounds the HTML pages parsed when the REST API is
// unavailable, so a hostile proxy or oversized response cannot exhaust memory.
const maxReleasePageBytes = 4 << 20

// readBoundedPage reads an HTML page and rejects responses above the limit
// instead of silently parsing a truncated document.
func readBoundedPage(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxReleasePageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxReleasePageBytes {
		return nil, fmt.Errorf("release page exceeds the %d byte limit", maxReleasePageBytes)
	}
	return data, nil
}

func parseReleaseAssets(data []byte, pageURL *url.URL) []ghAsset {
	assets := make([]ghAsset, 0)
	for _, match := range releaseAssetLinkPattern.FindAllStringSubmatch(string(data), -1) {
		assetURL, err := url.Parse(html.UnescapeString(match[1]))
		if err != nil || assetURL.Path == "" {
			continue
		}
		assetURL.Scheme = pageURL.Scheme
		assetURL.Host = pageURL.Host
		assets = append(assets, ghAsset{
			Name:               path.Base(assetURL.Path),
			BrowserDownloadUrl: assetURL.String(),
		})
	}
	return assets
}

func githubWebBaseURL(apiURL string) (string, error) {
	parsed, err := url.Parse(apiURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid github api URL: %s", apiURL)
	}
	if parsed.Host == "api.github.com" {
		parsed.Host = "github.com"
	}
	parsed.Path = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func releaseTagFromURL(releaseURL *url.URL) string {
	parts := strings.Split(strings.Trim(releaseURL.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "tag" || parts[i] == "download" {
			if tag, err := url.PathUnescape(parts[i+1]); err == nil {
				return tag
			}
		}
	}
	return ""
}

func (g *GitHubRegistry) fetchLatestTag(pkgName, baseURL string) (ghTag, error) {
	tagsURL := fmt.Sprintf("%s/repos/%s/tags", baseURL, pkgName)
	resp, err := g.doRequest("GET", tagsURL, "application/vnd.github.v3+json", nil, apiHTTPClient)
	if err != nil {
		return ghTag{}, apperr.Wrap(apperr.CodeNetwork, err, "failed to execute github tags request")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ghTag{}, errRepositoryNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return ghTag{}, apperr.New(apperr.CodeRegistry, "failed to get tag info for %s: HTTP %d", pkgName, resp.StatusCode)
	}
	var tags []ghTag
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return ghTag{}, apperr.Wrap(apperr.CodeRegistry, err, "failed to decode github tag metadata")
	}
	if len(tags) == 0 {
		return ghTag{}, apperr.New(apperr.CodeRegistry, "no releases or tags found for %s", pkgName)
	}
	return tags[0], nil
}
