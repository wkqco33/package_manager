package app

import (
	"errors"
	"fmt"
	"sync"

	"github.com/wkqco33/package_manager/internal/apps"
	"github.com/wkqco33/package_manager/internal/pkg"
)

const defaultAppsConcurrency = 4

// AppsInstaller coordinates concurrent installation of the default recommended app packages.
type AppsInstaller struct {
	Fetcher          pkg.RegistryFetcher
	InstallPath      string
	NewArchiver      ArchiverFactory
	Concurrency      int
	AllowSourceBuild bool
	Offline          bool
}

// AppsInstallResult represents the result of installing the default apps.
type AppsInstallResult struct {
	Installed []*pkg.Package
	Failed    map[string]error
}

type metadataTaskResult struct {
	index int
	app   apps.DefaultApp
	pkg   *pkg.Package
	err   error
}

// InstallApps installs the given default apps using goroutines with bounded concurrency.
func (s AppsInstaller) InstallApps(targets []apps.DefaultApp, dryRun bool) (*AppsInstallResult, error) {
	if s.Fetcher == nil {
		return nil, errors.New("apps installer requires a fetcher")
	}
	if s.NewArchiver == nil {
		return nil, errors.New("apps installer requires an archiver factory")
	}

	result := &AppsInstallResult{
		Failed: make(map[string]error),
	}
	if len(targets) == 0 {
		return result, nil
	}

	concurrency := s.Concurrency
	if concurrency <= 0 {
		concurrency = defaultAppsConcurrency
	}

	// Step 1: Fetch metadata in parallel with bounded concurrency
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	metaResults := make([]metadataTaskResult, len(targets))

	for i, target := range targets {
		wg.Add(1)
		sem <- struct{}{}

		go func(idx int, t apps.DefaultApp) {
			defer wg.Done()
			defer func() { <-sem }()

			p, err := s.Fetcher.GetMetadata(t.Name)
			if err != nil {
				metaResults[idx] = metadataTaskResult{index: idx, app: t, err: err}
				return
			}
			if p == nil {
				metaResults[idx] = metadataTaskResult{index: idx, app: t, err: fmt.Errorf("%s: metadata is nil", t.Name)}
				return
			}
			// Apply the predefined BinName to the metadata
			if t.BinName != "" {
				p.BinName = t.BinName
			}
			metaResults[idx] = metadataTaskResult{index: idx, app: t, pkg: p}
		}(i, target)
	}

	wg.Wait()

	var packagesToInstall []*pkg.Package
	for _, mr := range metaResults {
		if mr.err != nil {
			result.Failed[mr.app.Name] = mr.err
		} else if mr.pkg != nil {
			packagesToInstall = append(packagesToInstall, mr.pkg)
		}
	}

	if dryRun {
		result.Installed = packagesToInstall
		if len(result.Failed) > 0 {
			var errList []error
			for _, err := range result.Failed {
				errList = append(errList, err)
			}
			return result, errors.Join(errList...)
		}
		return result, nil
	}

	// Step 2: Install packages
	// Install each package individually so a failure in one still installs the rest
	installer := PackageInstaller{
		Fetcher:          s.Fetcher,
		InstallPath:      s.InstallPath,
		NewArchiver:      s.NewArchiver,
		AllowSourceBuild: s.AllowSourceBuild,
		Offline:          s.Offline,
	}

	for _, p := range packagesToInstall {
		if err := installer.Install([]*pkg.Package{p}); err != nil {
			result.Failed[p.Name] = err
		} else {
			result.Installed = append(result.Installed, p)
		}
	}

	if len(result.Failed) > 0 {
		var errList []error
		for _, err := range result.Failed {
			errList = append(errList, err)
		}
		return result, errors.Join(errList...)
	}

	return result, nil
}
