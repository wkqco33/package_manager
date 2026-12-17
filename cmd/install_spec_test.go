package cmd

import (
	"errors"
	"io"
	"testing"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// pinnedInstallFetcher records which resolver method the command used.
type pinnedInstallFetcher struct {
	requested  string
	constraint string
}

func (f *pinnedInstallFetcher) GetMetadata(name string) (*pkg.Package, error) {
	switch name {
	case "owner/app":
		return &pkg.Package{
			Name:                  "owner/app",
			Version:               "v1.0.0",
			Source:                "app.tar.gz",
			DependencyConstraints: map[string]string{"owner/lib": "^0.2.0"},
		}, nil
	case "owner/lib":
		return &pkg.Package{Name: "owner/lib", Version: "v0.3.0", Source: "lib.tar.gz"}, nil
	}
	return nil, errors.New("latest metadata was requested unexpectedly: " + name)
}

func (f *pinnedInstallFetcher) GetMetadataAt(name, version string) (*pkg.Package, error) {
	f.requested = name + "@" + version
	return &pkg.Package{Name: name, Version: version, Source: "pinned.tar.gz"}, nil
}

func (f *pinnedInstallFetcher) GetMetadataMatching(name, constraint string) (*pkg.Package, error) {
	f.constraint = name + "|" + constraint
	return &pkg.Package{Name: name, Version: "v0.2.9", Source: "matched.tar.gz"}, nil
}

func (f *pinnedInstallFetcher) DownloadSource(*pkg.Package) (io.ReadCloser, int64, error) {
	return nil, 0, errors.New("dry-run must not download")
}

func TestInstallCommandResolvesPinnedSpec(t *testing.T) {
	fetcher := &pinnedInstallFetcher{}
	command := newInstallCommand(installDependencies{
		LoadConfig:  func() (*config.Config, error) { return &config.Config{InstallPath: t.TempDir()}, nil },
		NewFetcher:  func(*config.Config) pkg.RegistryFetcher { return fetcher },
		NewArchiver: nil,
	})

	if err := command.Execute([]string{"owner/app@v1.2.3", "--dry-run"}); err != nil {
		t.Fatalf("install --dry-run error = %v", err)
	}
	if fetcher.requested != "owner/app@v1.2.3" {
		t.Fatalf("resolver called with %q, want the pinned spec to reach the registry", fetcher.requested)
	}
}

func TestInstallCommandResolvesDependencyConstraintThroughWrapper(t *testing.T) {
	fetcher := &pinnedInstallFetcher{}
	command := newInstallCommand(installDependencies{
		LoadConfig:  func() (*config.Config, error) { return &config.Config{InstallPath: t.TempDir()}, nil },
		NewFetcher:  func(*config.Config) pkg.RegistryFetcher { return fetcher },
		NewArchiver: nil,
	})

	if err := command.Execute([]string{"owner/app", "--dry-run"}); err != nil {
		t.Fatalf("install --dry-run error = %v", err)
	}
	if fetcher.constraint != "owner/lib|^0.2.0" {
		t.Fatalf("constraint lookup = %q, want the matcher to be used through the progress wrapper", fetcher.constraint)
	}
}

func TestUpdateMetadataFetcherForwardsOptionalInterfaces(t *testing.T) {
	underlying := &pinnedInstallFetcher{}
	wrapped := withUpdateProgress(underlying)

	versioned, ok := wrapped.(pkg.VersionedMetadataFetcher)
	if !ok {
		t.Fatal("wrapped update fetcher does not implement VersionedMetadataFetcher")
	}
	if _, err := versioned.GetMetadataAt("owner/app", "v1.2.3"); err != nil {
		t.Fatalf("GetMetadataAt failed: %v", err)
	}
	if underlying.requested != "owner/app@v1.2.3" {
		t.Fatalf("underlying pin = %q, want owner/app@v1.2.3", underlying.requested)
	}

	matcher, ok := wrapped.(pkg.ConstraintMetadataFetcher)
	if !ok {
		t.Fatal("wrapped update fetcher does not implement ConstraintMetadataFetcher")
	}
	if _, err := matcher.GetMetadataMatching("owner/lib", "^0.2.0"); err != nil {
		t.Fatalf("GetMetadataMatching failed: %v", err)
	}
	if underlying.constraint != "owner/lib|^0.2.0" {
		t.Fatalf("underlying constraint = %q, want owner/lib|^0.2.0", underlying.constraint)
	}
}
