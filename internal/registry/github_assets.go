package registry

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sort"
	"strings"

	"github.com/wkqco33/package_manager/internal/pkg"
)

type ppmMeta struct {
	Description           string            `json:"description"`
	Author                string            `json:"author"`
	Homepage              string            `json:"homepage"`
	BinName               string            `json:"bin_name"`
	Dependencies          []string          `json:"dependencies,omitempty"`
	DependencyConstraints map[string]string `json:"dependency_constraints,omitempty"`
}

// UnmarshalJSON accepts both the legacy string-array and the new map form.
func (m *ppmMeta) UnmarshalJSON(data []byte) error {
	var raw struct {
		Description           string            `json:"description"`
		Author                string            `json:"author"`
		Homepage              string            `json:"homepage"`
		BinName               string            `json:"bin_name"`
		Dependencies          json.RawMessage   `json:"dependencies"`
		DependencyConstraints map[string]string `json:"dependency_constraints"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Description, m.Author, m.Homepage, m.BinName = raw.Description, raw.Author, raw.Homepage, raw.BinName
	m.DependencyConstraints = raw.DependencyConstraints
	if len(raw.Dependencies) == 0 || string(raw.Dependencies) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw.Dependencies, &m.Dependencies); err == nil {
		return nil
	}
	return json.Unmarshal(raw.Dependencies, &m.DependencyConstraints)
}

func (g *GitHubRegistry) fetchAssetSignature(baseURL, pkgName string, assets []ghAsset, assetName string) (string, error) {
	var signatureAsset *ghAsset
	for i := range assets {
		if assets[i].Name == assetName+".sig" || assets[i].Name == assetName+".asc" {
			signatureAsset = &assets[i]
			break
		}
	}
	if signatureAsset == nil {
		return "", fmt.Errorf("signature asset for %s not found", assetName)
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases/assets/%d", strings.TrimRight(baseURL, "/"), pkgName, signatureAsset.Id)
	resp, err := g.doRequest("GET", endpoint, "application/octet-stream", nil, apiHTTPClient)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("signature asset returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	encoded := strings.TrimSpace(string(data))
	if decoded, decodeErr := base64.StdEncoding.DecodeString(encoded); decodeErr == nil {
		return base64.StdEncoding.EncodeToString(decoded), nil
	}
	return "", fmt.Errorf("invalid base64 signature")
}

func (g *GitHubRegistry) fetchAssetChecksum(baseURL, pkgName string, assets []ghAsset, assetName string) (string, error) {
	var checksumAsset *ghAsset
	for i := range assets {
		if assets[i].Name == assetName+".sha256" || assets[i].Name == assetName+".sha256sum" {
			checksumAsset = &assets[i]
			break
		}
	}
	if checksumAsset == nil {
		return "", fmt.Errorf("checksum asset for %s not found", assetName)
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases/assets/%d", strings.TrimRight(baseURL, "/"), pkgName, checksumAsset.Id)
	resp, err := g.doRequest("GET", endpoint, "application/octet-stream", nil, apiHTTPClient)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum asset returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", fmt.Errorf("invalid SHA-256 checksum")
	}
	for _, c := range fields[0] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return "", fmt.Errorf("invalid SHA-256 checksum")
		}
	}
	return strings.ToLower(fields[0]), nil
}

// assetSidecarSuffixes are suffixes of sidecar assets holding only checksums or signatures.
var assetSidecarSuffixes = []string{".sha256", ".sha256sum", ".sig", ".asc"}

// installableAssetNames returns the installable asset names to list in diagnostics
// in sorted order. Checksum and signature sidecars are excluded as install targets.
func installableAssetNames(assets []ghAsset) []string {
	names := make([]string, 0, len(assets))
	for _, asset := range assets {
		name := strings.TrimSpace(asset.Name)
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		sidecar := false
		for _, suffix := range assetSidecarSuffixes {
			if strings.HasSuffix(lower, suffix) {
				sidecar = true
				break
			}
		}
		if sidecar {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// newAssetDiagnostics builds diagnostics explaining why no release asset
// matched the current platform.
func newAssetDiagnostics(assets []ghAsset) *pkg.AssetDiagnostics {
	return &pkg.AssetDiagnostics{
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
		Available: installableAssetNames(assets),
	}
}

func (g *GitHubRegistry) isTrustedOwner(pkgName string) bool {
	owner := strings.SplitN(pkgName, "/", 2)[0]
	for _, trusted := range g.TrustedOwners {
		if strings.EqualFold(owner, strings.TrimSpace(trusted)) {
			return true
		}
	}
	return false
}

func (g *GitHubRegistry) findBestAsset(assets []ghAsset) *ghAsset {
	osNames := []string{runtime.GOOS}
	if runtime.GOOS == "darwin" {
		osNames = append(osNames, "macos", "apple-darwin")
	}
	archNames := []string{runtime.GOARCH}
	var forbiddenArch []string
	if runtime.GOARCH == "amd64" {
		archNames = append(archNames, "x86_64", "64bit")
		forbiddenArch = []string{"arm64", "aarch64", "armv"}
	} else if runtime.GOARCH == "arm64" {
		archNames = append(archNames, "aarch64")
		forbiddenArch = []string{"amd64", "x86_64", "x86", "i386"}
	}
	var bestAsset *ghAsset
	for _, asset := range assets {
		name := strings.ToLower(asset.Name)
		// OS matching
		osMatch := false
		for _, osName := range osNames {
			if strings.Contains(name, osName) {
				osMatch = true
				break
			}
		}
		if !osMatch {
			continue
		}
		// Architecture matching
		archMatch := false
		for _, archName := range archNames {
			if strings.Contains(name, archName) {
				archMatch = true
				break
			}
		}
		// Treat a forbidden architecture as a mismatch (e.g. amd64 on an arm64 host)
		for _, forbidden := range forbiddenArch {
			if strings.Contains(name, forbidden) {
				archMatch = false
				break
			}
		}
		if !archMatch {
			continue
		}
		// Return immediately when an archive (.tar.gz, .zip, .tgz) is found (higher priority)
		if strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tgz") {
			return &asset
		}
		// Keep a standalone binary as a candidate and continue searching for a better (archived) asset
		bestAsset = &asset
	}
	return bestAsset
}
