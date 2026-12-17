package pkg

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/platform"
)

// Package represents package metadata.
type Package struct {
	Name                  string            `json:"name"`
	Version               string            `json:"version"`
	Source                string            `json:"source"`
	RegistryURL           string            `json:"registry_url,omitempty"`
	AssetID               int64             `json:"asset_id"`                  // private asset ID
	SourceFallback        bool              `json:"source_fallback,omitempty"` // tag source fallback
	Checksum              string            `json:"checksum"`
	Signature             string            `json:"signature,omitempty"`
	SignaturePublicKey    string            `json:"signature_public_key,omitempty"`
	Description           string            `json:"description"`
	ReleaseNotes          string            `json:"release_notes,omitempty"`
	Author                string            `json:"author"`
	Homepage              string            `json:"homepage"`
	BinName               string            `json:"bin_name"` // actual binary name (if it differs)
	Dependencies          []string          `json:"dependencies,omitempty"`
	DependencyConstraints map[string]string `json:"dependency_constraints,omitempty"`
	// AssetDiagnostics records why release asset selection failed and fell
	// back to the source tarball. It only refines install failure messages,
	// so it is not serialized to ppm-meta.json or ppm.lock.
	AssetDiagnostics *AssetDiagnostics `json:"-" yaml:"-"`
}

// AssetDiagnostics holds diagnostics for a release asset selection failure.
type AssetDiagnostics struct {
	// Platform is the runtime platform used to select assets (e.g. darwin/arm64).
	Platform string
	// Available is the list of installable asset names present in the release.
	Available []string
}

// maxDiagnosticAssets caps the number of assets listed in an error message.
const maxDiagnosticAssets = 10

// Validate checks that the required fields of a Package are set.
func (p *Package) Validate() error {
	if p.Name == "" {
		return apperr.New(apperr.CodeInvalidInput, "package name is empty")
	}
	if p.Version == "" {
		return apperr.New(apperr.CodeInvalidInput, "package version is empty")
	}
	if p.Source == "" {
		return apperr.New(apperr.CodeInvalidInput, "package source URL is empty")
	}
	return nil
}

// RegistryFetcher fetches registry metadata and downloads sources.
type RegistryFetcher interface {
	GetMetadata(pkgName string) (*Package, error)
	DownloadSource(pkg *Package) (io.ReadCloser, int64, error) // source archive reader and size
}

// ResumableRegistryFetcher optionally supports HTTP Range-based downloads.
type ResumableRegistryFetcher interface {
	RegistryFetcher
	DownloadSourceAt(pkg *Package, offset int64) (io.ReadCloser, int64, bool, error)
}

// VersionedMetadataFetcher optionally resolves an explicit release tag.
type VersionedMetadataFetcher interface {
	GetMetadataAt(pkgName, version string) (*Package, error)
}

// ConstraintMetadataFetcher optionally selects the highest release matching a
// semver constraint instead of always using the latest release.
type ConstraintMetadataFetcher interface {
	GetMetadataMatching(pkgName, constraint string) (*Package, error)
}

// SplitSpec splits an install spec such as "owner/repo@v1.2.3" into the package
// name and its pinned version. A spec without "@" yields an empty version.
func SplitSpec(spec string) (name, version string) {
	spec = strings.TrimSpace(spec)
	if at := strings.LastIndex(spec, "@"); at > 0 {
		return strings.TrimSpace(spec[:at]), strings.TrimSpace(spec[at+1:])
	}
	return spec, ""
}

// Archiver extracts archives and links binaries.
type Archiver interface {
	Extract(r io.Reader, destDir string) error
	Link(extractedDir, binName, targetLink string) error
}

// Uninstall removes the package along with its binary and link.
func Uninstall(pkgName, installPath string) error {
	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		return err
	}
	safeName := filepath.Base(pkgName)
	// Read installed package metadata to determine BinName
	baseBinName := safeName
	entries, err := os.ReadDir(packagesDir)
	if err == nil {
		prefix := safeName + "-"
		for _, entry := range entries {
			if entry.IsDir() && (entry.Name() == safeName || strings.HasPrefix(entry.Name(), prefix)) {
				metaPath := filepath.Join(packagesDir, entry.Name(), "ppm-meta.json")
				data, readErr := os.ReadFile(metaPath)
				if readErr == nil {
					var p Package
					if json.Unmarshal(data, &p) == nil && p.BinName != "" {
						baseBinName = p.BinName
						break
					}
				}
			}
		}
	}
	binName := platform.ExecutableName(baseBinName)
	targetLink := filepath.Join(installPath, binName)
	// 1) Remove the binary or symlink from installPath
	if _, err := os.Stat(targetLink); err == nil {
		logger.Debug("Removing binary/link", "path", targetLink)
		if err := os.Remove(targetLink); err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to remove binary/link")
		}
	} else if !os.IsNotExist(err) {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to check binary/link status")
	}
	// 2) Remove every version of the package from packagesDir
	if err != nil && os.IsNotExist(err) && entries == nil {
		return nil // nothing to remove
	}
	// Re-read the directory and proceed (entries was loaded only when err == nil above)
	if entries == nil {
		entries, err = os.ReadDir(packagesDir)
		if err != nil && os.IsNotExist(err) {
			return nil
		}
	}
	removedCount := 0
	prefix := safeName + "-"
	for _, entry := range entries {
		if entry.IsDir() && (entry.Name() == safeName || strings.HasPrefix(entry.Name(), prefix)) {
			targetDir := filepath.Join(packagesDir, entry.Name())
			logger.Debug("Removing package directory", "path", targetDir)
			if err := os.RemoveAll(targetDir); err != nil {
				logger.Warn("Failed to remove directory: %s (%v)", targetDir, err)
			} else {
				removedCount++
			}
		}
	}
	if removedCount > 0 {
		logger.Success("Successfully uninstalled %s (removed %d version(s))", pkgName, removedCount)
	} else {
		logger.Warn("No installed files found for %s, but ensured binary/link is removed.", pkgName)
	}
	return nil
}

func saveMetadata(dir string, p *Package) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "ppm-meta.json"), data, 0644)
}

// ListInstalled scans the packages directory and returns the installed list.
func ListInstalled(packagesDir string) ([]*Package, error) {
	entries, err := os.ReadDir(packagesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Package{}, nil
		}
		return nil, err
	}
	var packages []*Package
	for _, entry := range entries {
		if entry.IsDir() {
			metaPath := filepath.Join(packagesDir, entry.Name(), "ppm-meta.json")
			data, err := os.ReadFile(metaPath)
			if err != nil {
				// Legacy package without metadata
				packages = append(packages, &Package{
					Name: entry.Name(),
				})
				continue
			}
			var p Package
			if err := json.Unmarshal(data, &p); err == nil {
				packages = append(packages, &p)
			} else {
				// Include as legacy when metadata is corrupted
				packages = append(packages, &Package{
					Name: entry.Name(),
				})
			}
		}
	}
	return packages, nil
}
