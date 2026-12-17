package registry

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// DownloadSource returns the source archive from the beginning.
func (g *GitHubRegistry) DownloadSource(p *pkg.Package) (io.ReadCloser, int64, error) {
	body, size, _, err := g.DownloadSourceAt(p, 0)
	return body, size, err
}

// DownloadSourceAt uses HTTP Range when offset is non-zero. The bool result
// tells callers whether the server accepted the range (206 Partial Content).
func (g *GitHubRegistry) DownloadSourceAt(p *pkg.Package, offset int64) (io.ReadCloser, int64, bool, error) {
	// browser_download_url is the URL from which GitHub serves public assets as
	// raw bytes. Calling the Asset API endpoint on a public repository without a
	// token can make GitHub return JSON metadata (or an error response) instead of
	// the asset, and saving that response as a binary causes "Exec format error".
	//
	// Without a token, use browser_download_url; with a token, use the Asset API
	// endpoint so private repositories are also supported. Legacy metadata without
	// Source uses the API endpoint as a fallback regardless of whether a token is
	// present.
	downloadURL := p.Source
	acceptHeader := ""
	if p.AssetID > 0 && (g.Token != "" || downloadURL == "") {
		assetBaseURL := p.RegistryURL
		if assetBaseURL == "" {
			assetBaseURL = g.URL
		}
		downloadURL = fmt.Sprintf("%s/repos/%s/releases/assets/%d", strings.TrimRight(assetBaseURL, "/"), p.Name, p.AssetID)
		acceptHeader = "application/octet-stream"
	}
	if downloadURL == "" {
		return nil, 0, false, apperr.New(apperr.CodeNetwork, "download URL is empty for %s", p.Name)
	}
	var lastErr error
	for attempt := 1; attempt <= downloadMaxAttempts; attempt++ {
		var extraHeaders map[string]string
		if offset > 0 {
			extraHeaders = map[string]string{"Range": fmt.Sprintf("bytes=%d-", offset)}
		}
		resp, err := g.doRequest("GET", downloadURL, acceptHeader, extraHeaders, downloadHTTPClient)
		if err == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) {
			return resp.Body, resp.ContentLength, offset > 0 && resp.StatusCode == http.StatusPartialContent, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			resp.Body.Close()
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				break
			}
		}
		if attempt < downloadMaxAttempts {
			time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
		}
	}
	return nil, 0, false, apperr.Wrap(apperr.CodeNetwork, lastErr, "failed to download source after retries")
}
