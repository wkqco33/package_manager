package cmd

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkqco33/package_manager/internal/app"
	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/ui"

	"github.com/wkqco33/wcli"
)

var (
	cleanAll   bool
	cleanYes   bool
	cleanForce bool
)

type cleanDependencies struct {
	LoadConfig     func() (*config.Config, error)
	GetPackagesDir func() (string, error)
}

func defaultCleanDependencies() cleanDependencies {
	return cleanDependencies{
		LoadConfig:     config.LoadConfig,
		GetPackagesDir: config.GetPackagesDir,
	}
}

// cleanCmd is the clean command.
var cleanCmd = newCleanCommand(defaultCleanDependencies())

func newCleanCommand(deps cleanDependencies) *wcli.Command {
	command := &wcli.Command{
		Use:   "clean",
		Short: "패키지 캐시 및 사용하지 않는 버전 삭제",
		Long:  `설치된 패키지 중 현재 사용하지 않는 구버전이나 캐시 파일들을 정리합니다.`,
		Run: func(ctx *wcli.Context) error {
			cfg, err := deps.LoadConfig()
			if err != nil {
				if err == config.ErrConfigNotFound {
					return apperr.New(apperr.CodeConfig, "설정 파일을 찾을 수 없습니다. 'ppm init'을 먼저 실행해주세요.")
				} else {
					return err
				}
			}

			packagesDir, err := deps.GetPackagesDir()
			if err != nil {
				return err
			}

			if cleanAll {
				if err := requireDestructiveConfirmation("clean --all", cleanYes || cleanForce); err != nil {
					return err
				}
				return performCleanAll(packagesDir, cfg.InstallPath)
			}
			return performCleanUnused(packagesDir, cfg.InstallPath)
		},
	}
	command.Flags().BoolVar(&cleanAll, "all", "a", false, "모든 설치된 패키지 및 링크 삭제")
	command.Flags().BoolVar(&cleanYes, "yes", "y", false, "확인 없이 실행")
	command.Flags().BoolVar(&cleanForce, "force", "f", false, "확인 없이 강제 실행")
	return command
}

func performCleanAll(packagesDir, installPath string) error {
	logger.Info("모든 패키지 및 링크를 삭제합니다...")
	spinner := ui.NewSpinner("패키지 및 링크를 정리하는 중...")
	spinner.Start()
	defer spinner.Stop()
	cleaner := app.PackageCleaner{
		ReadDir:   os.ReadDir,
		RemoveAll: os.RemoveAll,
		Remove:    os.Remove,
		Readlink:  os.Readlink,
	}
	result, err := cleaner.CleanAll(packagesDir, installPath)
	spinner.Stop()
	if err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "패키지 정리 실패")
	}
	if result.PackagesRemoved {
		logger.Success("패키지 디렉토리가 성공적으로 삭제되었습니다.")
	}
	logger.Success("정리가 완료되었습니다. 링크 %d개를 삭제했습니다.", result.LinksRemoved)
	return nil
}

func performCleanUnused(packagesDir, installPath string) error {
	logger.Info("사용하지 않는 구버전 패키지를 정리합니다...")
	spinner := ui.NewSpinner("사용하지 않는 패키지를 정리하는 중...")
	spinner.Start()
	defer spinner.Stop()
	cleaner := app.PackageCleaner{
		ReadDir:           os.ReadDir,
		RemoveAll:         os.RemoveAll,
		CollectActiveDirs: collectActiveDirs,
	}
	removedCount, err := cleaner.CleanUnused(packagesDir, installPath)
	spinner.Stop()
	if err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "패키지 정리 실패")
	}
	if removedCount == 0 {
		logger.Success("정리할 사용하지 않는 패키지가 없습니다.")
	} else {
		logger.Success("총 %d개의 사용하지 않는 패키지를 정리했습니다.", removedCount)
	}
	return nil
}

// collectActiveDirs returns the set of direct child directory names under packagesDir
// that are currently active based on the binaries installed in installPath.
//
// On Unix, installed binaries are symlinks into packagesDir, so we use the link target;
// on Windows files are copied instead of symlinked (see archive.*.Link), so no link exists.
// For copies, a package directory is active when it holds a file matching the installed binary.
func collectActiveDirs(packagesDir, installPath string, pkgEntries []os.DirEntry) map[string]bool {
	activeDirs := make(map[string]bool)

	entries, err := os.ReadDir(installPath)
	if err != nil {
		// If the install path cannot be read, active versions cannot be determined reliably.
		return activeDirs
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fullPath := filepath.Join(installPath, entry.Name())

		// 1) Symlink (Unix): identify the active directory from the link target
		if linkTarget, err := os.Readlink(fullPath); err == nil {
			if name := activeDirFromLinkTarget(packagesDir, linkTarget); name != "" {
				activeDirs[name] = true
				logger.Debug("active package detected via link", "package", name)
			}
			continue
		}

		// 2) Regular file (Windows copy, etc.): identify the active directory by content comparison
		info, err := entry.Info()
		if err != nil {
			continue
		}
		installedHash, err := hashFile(fullPath)
		if err != nil {
			continue
		}
		for _, pe := range pkgEntries {
			if !pe.IsDir() || activeDirs[pe.Name()] {
				continue
			}
			pkgDir := filepath.Join(packagesDir, pe.Name())
			if dirContainsMatchingFile(pkgDir, info.Size(), installedHash) {
				activeDirs[pe.Name()] = true
				logger.Debug("active package detected via copy", "package", pe.Name())
				break
			}
		}
	}

	return activeDirs
}

// activeDirFromLinkTarget returns the name of the packagesDir child directory when the
// symlink target points inside packagesDir.
// Example: .../packages/repo-v1.0.0/repo -> repo-v1.0.0
func activeDirFromLinkTarget(packagesDir, linkTarget string) string {
	if !strings.Contains(linkTarget, packagesDir) {
		return ""
	}
	rel, err := filepath.Rel(packagesDir, linkTarget)
	if err != nil {
		return ""
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	if len(parts) == 0 || parts[0] == "" || parts[0] == ".." {
		return ""
	}
	return parts[0]
}

// dirContainsMatchingFile reports whether dir contains a file with the given size and SHA-256 hash.
func dirContainsMatchingFile(dir string, size int64, target [sha256.Size]byte) bool {
	found := false
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		// Filter by size first, then compare the hash.
		if info.Size() != size {
			return nil
		}
		if h, err := hashFile(path); err == nil && h == target {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// hashFile computes the SHA-256 hash of a file.
func hashFile(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func init() {
	rootCmd.AddCommand(cleanCmd)
}
