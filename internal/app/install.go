// Package app contains application services that orchestrate domain operations
// without depending on the CLI framework.
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/platform"
)

// ArchiverFactory creates the archive implementation appropriate for a source.
type ArchiverFactory func(source, binName string) pkg.Archiver

// PackageInstaller coordinates installation of already-resolved packages.
// Metadata resolution remains separate so both stages can be tested independently.
type PackageInstaller struct {
	Fetcher          pkg.RegistryFetcher
	InstallPath      string
	NewArchiver      ArchiverFactory
	AllowSourceBuild bool
	Offline          bool
	Atomic           bool
	// Concurrency bounds how many packages are downloaded and extracted at once.
	// Values below 2 keep the sequential install path.
	Concurrency int
}

// Install installs packages in the supplied order and reports all failures.
// Keeping the order deterministic is important because dependencies are resolved
// before this service is called. Failed packages are always reported in input
// order, even when downloads run concurrently.
func (s PackageInstaller) Install(packages []*pkg.Package) error {
	if s.Fetcher == nil {
		return errors.New("package installer requires a fetcher")
	}
	if s.NewArchiver == nil {
		return errors.New("package installer requires an archiver factory")
	}

	var rollback *installRollback
	if s.Atomic {
		var err error
		rollback, err = newInstallRollback(packages, s.InstallPath)
		if err != nil {
			return err
		}
	}

	results := make([]error, len(packages))
	concurrency := s.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency == 1 {
		for i, p := range packages {
			results[i] = s.installOne(p)
		}
	} else {
		// Packages that share a target binary name (or base name) touch the same
		// cache file, extract directory and install link, so each group runs in
		// input order while different groups run concurrently.
		groups := installGroups(packages)
		var wg sync.WaitGroup
		sem := make(chan struct{}, concurrency)
		for _, indexes := range groups {
			wg.Add(1)
			go func(indexes []int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				for _, index := range indexes {
					results[index] = s.installOne(packages[index])
				}
			}(indexes)
		}
		wg.Wait()
	}

	var failures []error
	for _, result := range results {
		if result != nil {
			failures = append(failures, result)
		}
	}
	if len(failures) > 0 {
		if rollback != nil {
			rollback.Restore()
		}
		return errors.Join(failures...)
	}
	return nil
}

// installGroups groups package indexes that must run sequentially because they
// write to the same cache file, extract directory or install link. Packages that
// share either the base name of the package or the effective binary name are
// merged into one group; group order follows the first appearance in the input.
func installGroups(packages []*pkg.Package) [][]int {
	parent := make([]int, len(packages))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		rootA, rootB := find(a), find(b)
		if rootA == rootB {
			return
		}
		if rootA < rootB {
			parent[rootB] = rootA
			return
		}
		parent[rootA] = rootB
	}

	owner := make(map[string]int, len(packages))
	for i, p := range packages {
		if p == nil {
			continue
		}
		keys := []string{filepath.Base(p.Name)}
		if p.BinName != "" {
			keys = append(keys, p.BinName)
		}
		for _, key := range keys {
			if other, ok := owner[key]; ok {
				union(i, other)
				continue
			}
			owner[key] = i
		}
	}

	groups := make([][]int, 0, len(packages))
	indexOfGroup := make(map[int]int, len(packages))
	for i := range packages {
		root := find(i)
		if groupIndex, ok := indexOfGroup[root]; ok {
			groups[groupIndex] = append(groups[groupIndex], i)
			continue
		}
		indexOfGroup[root] = len(groups)
		groups = append(groups, []int{i})
	}
	return groups
}

// installOne downloads, verifies, extracts and links a single package.
func (s PackageInstaller) installOne(p *pkg.Package) error {
	if p == nil {
		return errors.New("cannot install nil package")
	}

	binName := filepath.Base(p.Name)
	if p.BinName != "" {
		binName = p.BinName
	}
	archiver := s.NewArchiver(p.Source, binName)
	if archiver == nil {
		return fmt.Errorf("%s: archiver factory returned nil", p.Name)
	}
	if err := pkg.InstallWithPackageOptions(p, s.Fetcher, archiver, s.InstallPath, pkg.InstallOptions{AllowSourceBuild: s.AllowSourceBuild, Offline: s.Offline}); err != nil {
		return fmt.Errorf("%s: %w", p.Name, err)
	}
	return nil
}

type fileSnapshot struct {
	path    string
	missing bool
	link    string
	data    []byte
	mode    os.FileMode
}

type installRollback struct {
	files   []fileSnapshot
	newDirs []string
}

func newInstallRollback(packages []*pkg.Package, installPath string) (*installRollback, error) {
	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		return nil, err
	}
	r := &installRollback{}
	seen := make(map[string]bool)
	for _, p := range packages {
		if p == nil {
			return nil, errors.New("atomic install cannot include nil package")
		}
		bin := filepath.Base(p.Name)
		if p.BinName != "" {
			bin = p.BinName
		}
		target := filepath.Join(installPath, platform.ExecutableName(bin))
		if !seen[target] {
			r.files = append(r.files, snapshotFile(target))
			seen[target] = true
		}
		dir := filepath.Join(packagesDir, filepath.Base(p.Name)+"-"+p.Version)
		if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
			r.newDirs = append(r.newDirs, dir)
		}
	}
	return r, nil
}

func snapshotFile(path string) fileSnapshot {
	if link, err := os.Readlink(path); err == nil {
		return fileSnapshot{path: path, link: link}
	}
	info, err := os.Stat(path)
	if err != nil {
		return fileSnapshot{path: path, missing: true}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileSnapshot{path: path, missing: true}
	}
	return fileSnapshot{path: path, data: data, mode: info.Mode()}
}

func (r *installRollback) Restore() {
	for _, dir := range r.newDirs {
		_ = os.RemoveAll(dir)
	}
	for _, f := range r.files {
		_ = os.Remove(f.path)
		if f.missing {
			continue
		}
		if f.link != "" {
			_ = os.Symlink(f.link, f.path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.path), 0755); err != nil {
			continue
		}
		if err := os.WriteFile(f.path, f.data, f.mode.Perm()); err == nil {
			_ = os.Chmod(f.path, f.mode)
		}
	}
}
