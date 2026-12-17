package pkg

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/platform"
	"github.com/wkqco33/package_manager/internal/ui"
)

// Install fetches metadata first and then performs the installation.
func Install(pkgName string, fetcher RegistryFetcher, archiver Archiver, installPath string) error {
	spinner := ui.NewSpinner("Fetching metadata for " + pkgName + "...")
	spinner.Start()
	p, err := fetcher.GetMetadata(pkgName)
	spinner.Stop()
	if err != nil {
		return apperr.Wrap(apperr.CodeRegistry, err, "metadata fetch error")
	}
	logger.Success("Metadata fetched successfully")
	return InstallWithPackage(p, fetcher, archiver, installPath)
}

// InstallOptions controls potentially unsafe installation fallbacks.
type InstallOptions struct {
	// AllowSourceBuild permits building an untrusted source archive locally when
	// it does not contain a suitable pre-built executable.
	AllowSourceBuild bool
	// Offline prevents network access when the archive is not already cached.
	Offline bool
}

// InstallWithPackage preserves the library's historical behavior and allows
// source builds. CLI callers should use InstallWithPackageOptions explicitly.
func InstallWithPackage(p *Package, fetcher RegistryFetcher, archiver Archiver, installPath string) error {
	return InstallWithPackageOptions(p, fetcher, archiver, installPath, InstallOptions{AllowSourceBuild: true})
}

// InstallWithPackageOptions installs using already fetched metadata.
func InstallWithPackageOptions(p *Package, fetcher RegistryFetcher, archiver Archiver, installPath string, options InstallOptions) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.SourceFallback && !options.AllowSourceBuild {
		return apperr.New(apperr.CodeArchive, "%s", sourceFallbackMessage(p))
	}
	// Check whether it is already installed
	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		return err
	}
	safeName := filepath.Base(p.Name)
	extractDir := filepath.Join(packagesDir, fmt.Sprintf("%s-%s", safeName, p.Version))
	baseBinName := safeName
	if p.BinName != "" {
		baseBinName = p.BinName
	}
	binName := platform.ExecutableName(baseBinName)
	targetLink := filepath.Join(installPath, binName)
	if _, err := os.Stat(extractDir); err == nil {
		// If the same version exists, only verify the link
		logger.Info("%s version %s is already installed. Ensuring link...", p.Name, p.Version)
		if err := archiver.Link(extractDir, binName, targetLink); err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "linking error")
		}
		logger.Success("%s is already up to date.", p.Name)
		return nil
	}
	var cacheFilePath string
	var useCache bool
	cacheDir, err := config.GetCacheDir()
	if err == nil {
		_ = os.MkdirAll(cacheDir, 0755)
		ext := ".tar.gz"
		if strings.HasSuffix(strings.ToLower(p.Source), ".zip") {
			ext = ".zip"
		} else if strings.HasSuffix(strings.ToLower(p.Source), ".tgz") {
			ext = ".tgz"
		}
		cacheFilePath = filepath.Join(cacheDir, fmt.Sprintf("%s-%s%s", safeName, p.Version, ext))
		if _, err := os.Stat(cacheFilePath); err == nil {
			useCache = true
		}
	}
	var archiveFile *os.File
	var archiveSize int64
	if useCache {
		logger.Info("Using cached archive: %s", cacheFilePath)
		file, err := os.Open(cacheFilePath)
		if err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to open cache file")
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to stat cache file")
		}
		archiveFile = file
		archiveSize = info.Size()
	} else {
		if options.Offline {
			return apperr.New(apperr.CodeNetwork, "offline mode: %s %s가 캐시에 없습니다", p.Name, p.Version)
		}
		logger.Info("Downloading %s version %s...", p.Name, p.Version)
		partPath := cacheFilePath + ".part"
		var offset int64
		if info, statErr := os.Stat(partPath); statErr == nil {
			offset = info.Size()
		}
		var body io.ReadCloser
		var size int64
		var resumed bool
		if resumable, ok := fetcher.(ResumableRegistryFetcher); ok {
			body, size, resumed, err = resumable.DownloadSourceAt(p, offset)
		} else {
			body, size, err = fetcher.DownloadSource(p)
		}
		if err != nil {
			return apperr.Wrap(apperr.CodeNetwork, err, "download error")
		}
		defer body.Close()
		if !resumed {
			offset = 0
		}
		flags := os.O_CREATE | os.O_WRONLY
		if offset > 0 {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		partFile, err := os.OpenFile(partPath, flags, 0600)
		if err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to open partial cache")
		}
		bar := ui.NewProgressBar(size+offset, 40, "Downloading")
		progressBody := &ui.ProgressReader{Reader: body, Bar: bar}
		written, err := io.Copy(partFile, progressBody)
		progressBody.Close()
		closeErr := partFile.Close()
		if err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to write cache file")
		}
		if closeErr != nil {
			return apperr.Wrap(apperr.CodeFileSystem, closeErr, "failed to close cache file")
		}
		archiveSize = offset + written
		if err := os.Rename(partPath, cacheFilePath); err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to finalize cache file")
		}
		file, err := os.Open(cacheFilePath)
		if err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to open finalized cache file")
		}
		archiveFile = file
	}
	defer archiveFile.Close()
	if err := verifyChecksum(archiveFile, p.Checksum); err != nil {
		if cacheFilePath != "" {
			_ = os.Remove(cacheFilePath)
		}
		return apperr.Wrap(apperr.CodeArchive, err, "archive checksum verification failed")
	}
	if p.Signature != "" {
		if err := verifySignature(archiveFile, p.Signature, p.SignaturePublicKey); err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "archive signature verification failed")
		}
	}
	// Render extraction progress for the final file
	bar := ui.NewProgressBar(archiveSize, 40, "Extracting")
	progressReader := &ui.ProgressReader{Reader: archiveFile, Bar: bar}
	logger.Debug("Extracting archive", "dest", extractDir)
	extractErr := archiver.Extract(progressReader, extractDir)
	progressReader.Close()
	if extractErr != nil {
		return apperr.Wrap(apperr.CodeArchive, extractErr, "extraction error")
	}
	// Save metadata for the update command
	if err := saveMetadata(extractDir, p); err != nil {
		logger.Warn("Failed to save metadata: %v", err)
	}
	// Create the binary link
	logger.Debug("Linking binary", "src", extractDir, "link", targetLink)
	// Default: assume the binary inside the archive matches the repo name (safeName)
	if err := linkInstalledBinary(archiver, extractDir, binName, targetLink, options.AllowSourceBuild); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "linking error")
	}
	logger.Success("Successfully installed %s!", p.Name)
	return nil
}

func linkInstalledBinary(archiver Archiver, extractDir, binName, targetLink string, allowSourceBuild bool) error {
	if err := archiver.Link(extractDir, binName, targetLink); err == nil {
		return nil
	} else if !allowSourceBuild {
		return apperr.New(apperr.CodeArchive, "packaged executable %s not found; source builds are disabled (use --from-source only for trusted repositories)", binName)
	} else {
		attempted, buildErr := buildGoSourceFallback(extractDir, binName)
		if !attempted {
			return err
		}
		if buildErr != nil {
			return apperr.New(apperr.CodeArchive, "failed to find packaged binary and build from source: link error: %v; build error: %v", err, buildErr)
		}
		if err := archiver.Link(extractDir, binName, targetLink); err != nil {
			return apperr.Wrap(apperr.CodeFileSystem, err, "failed to link built binary")
		}
		return nil
	}
}
