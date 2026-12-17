package cmd

import (
	"fmt"

	"sync"

	"github.com/wkqco33/wcli"

	"github.com/wkqco33/package_manager/internal/app"
	"github.com/wkqco33/package_manager/internal/archive"
	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/registry"
	"github.com/wkqco33/package_manager/internal/ui"
)

type updateDependencies struct {
	LoadConfig     func() (*config.Config, error)
	GetPackagesDir func() (string, error)
	ListInstalled  func(string) ([]*pkg.Package, error)
	NewFetcher     func(*config.Config) pkg.RegistryFetcher
	NewArchiver    app.ArchiverFactory
}

func defaultUpdateDependencies() updateDependencies {
	return updateDependencies{
		LoadConfig:     config.LoadConfig,
		GetPackagesDir: config.GetPackagesDir,
		ListInstalled:  pkg.ListInstalled,
		NewFetcher: func(cfg *config.Config) pkg.RegistryFetcher {
			return registry.NewGitHubRegistry(cfg.AuthToken, cfg.RegistryURL, cfg.Registries, cfg.TrustedOwners, cfg.RequireChecksum, cfg.RequireSignature, cfg.SignaturePublicKey)
		},
		NewArchiver: archive.NewArchiver,
	}
}

// updateCmd is the update command.
var updateCmd = newUpdateCommand(defaultUpdateDependencies())

var updateCheck bool

func newUpdateCommand(deps updateDependencies) *wcli.Command {
	return &wcli.Command{
		Use:   "update [package...]",
		Short: "설치된 패키지 업데이트",
		Long:  `설치된 패키지를 최신 버전으로 업데이트합니다. 인자가 없으면 모든 패키지를 업데이트합니다.`,
		Run: func(ctx *wcli.Context) error {
			cfg, err := deps.LoadConfig()
			if err != nil {
				return err
			}
			packagesDir, err := deps.GetPackagesDir()
			if err != nil {
				return err
			}
			installed, err := deps.ListInstalled(packagesDir)
			if err != nil {
				return err
			}
			fetcher := deps.NewFetcher(cfg)
			if fetcher == nil {
				return fmt.Errorf("update command requires a registry fetcher")
			}
			metadataFetcher := withUpdateProgress(fetcher)
			updater := app.PackageUpdater{
				Fetcher:         fetcher,
				MetadataFetcher: metadataFetcher,
				InstallPath:     cfg.InstallPath,
				NewArchiver:     deps.NewArchiver,
			}
			if updateCheck {
				results, checkErr := updater.Check(installed)
				if checkErr != nil {
					return checkErr
				}
				for _, res := range results {
					if res.HasUpdate {
						logger.Info("%s: %s -> %s", res.Package.Name, res.Package.Version, res.Latest.Version)
					}
				}
				return nil
			}
			result, err := updater.Update(installed, ctx.Args)
			if err != nil {
				logger.Error("Update failed: %v", err)
				return err
			}
			if result.Legacy > 0 {
				logger.Warn("%d개의 레거시 패키지는 자동 업데이트를 지원하지 않습니다.", result.Legacy)
			}
			if result.Updated == 0 && result.Skipped == 0 {
				logger.Info("업데이트할 패키지가 없습니다.")
				return nil
			}
			logger.Success("업데이트가 완료되었습니다. (설치: %d, 최신 상태: %d)", result.Updated, result.Skipped)
			return nil
		},
	}
}

type updateMetadataFetcher struct {
	fetcher pkg.MetadataFetcher
	mu      sync.Mutex
	spinner *ui.Spinner
	active  int
}

func (f *updateMetadataFetcher) GetMetadata(name string) (*pkg.Package, error) {
	defer f.wrap()()
	return f.fetcher.GetMetadata(name)
}

// wrap starts the shared metadata spinner and returns the release function.
func (f *updateMetadataFetcher) wrap() func() {
	f.mu.Lock()
	if f.active == 0 {
		f.spinner = ui.NewSpinner("Checking package metadata...")
		f.spinner.Start()
	}
	f.active++
	f.mu.Unlock()

	return func() {
		f.mu.Lock()
		f.active--
		if f.active == 0 && f.spinner != nil {
			f.spinner.Stop()
			f.spinner = nil
		}
		f.mu.Unlock()
	}
}

// GetMetadataAt forwards pinned lookups so the update spinner does not hide the
// optional registry capabilities.
func (f *updateMetadataFetcher) GetMetadataAt(name, version string) (*pkg.Package, error) {
	versioned, ok := f.fetcher.(pkg.VersionedMetadataFetcher)
	if !ok {
		return nil, fmt.Errorf("pinned versions are not supported by this registry")
	}
	defer f.wrap()()
	return versioned.GetMetadataAt(name, version)
}

// GetMetadataMatching forwards constraint lookups to the underlying fetcher.
func (f *updateMetadataFetcher) GetMetadataMatching(name, constraint string) (*pkg.Package, error) {
	matcher, ok := f.fetcher.(pkg.ConstraintMetadataFetcher)
	if !ok {
		return nil, fmt.Errorf("constraint resolution is not supported by this registry")
	}
	defer f.wrap()()
	return matcher.GetMetadataMatching(name, constraint)
}

func withUpdateProgress(fetcher pkg.MetadataFetcher) pkg.MetadataFetcher {
	return &updateMetadataFetcher{fetcher: fetcher}
}

func init() {
	rootCmd.AddCommand(updateCmd)
	updateCmd.Flags().BoolVar(&updateCheck, "check", "", false, "업데이트하지 않고 최신 버전만 확인")
}
