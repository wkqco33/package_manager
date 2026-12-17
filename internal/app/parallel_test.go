package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/platform"
)

// trackingFetcher records how many downloads overlap so the test can prove the
// concurrent install path is actually used.
type trackingFetcher struct {
	mu          sync.Mutex
	inflight    int
	maxInflight int
	delay       time.Duration
}

func (f *trackingFetcher) GetMetadata(string) (*pkg.Package, error) { return nil, nil }

func (f *trackingFetcher) DownloadSource(*pkg.Package) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	f.inflight++
	if f.inflight > f.maxInflight {
		f.maxInflight = f.inflight
	}
	f.mu.Unlock()

	time.Sleep(f.delay)

	f.mu.Lock()
	f.inflight--
	f.mu.Unlock()
	return io.NopCloser(strings.NewReader("archive")), int64(len("archive")), nil
}

type failingNameArchiver struct{ failFor map[string]bool }

func (a *failingNameArchiver) Extract(_ io.Reader, dest string) error {
	return os.MkdirAll(dest, 0755)
}

func (a *failingNameArchiver) Link(_, binName, _ string) error {
	// Windows appends ".exe" to the linked binary name.
	name := strings.TrimSuffix(binName, filepath.Ext(binName))
	if a.failFor[binName] || a.failFor[name] {
		return os.ErrInvalid
	}
	return nil
}

func TestInstallRunsDownloadsConcurrently(t *testing.T) {
	isolateTestHome(t)
	fetcher := &trackingFetcher{delay: 20 * time.Millisecond}
	service := PackageInstaller{
		Fetcher:     fetcher,
		InstallPath: t.TempDir(),
		Concurrency: 3,
		NewArchiver: func(_, _ string) pkg.Archiver { return &failingNameArchiver{} },
	}

	packages := []*pkg.Package{
		{Name: "owner/a", Version: "v1.0.0", Source: "a.tar.gz"},
		{Name: "owner/b", Version: "v1.0.0", Source: "b.tar.gz"},
		{Name: "owner/c", Version: "v1.0.0", Source: "c.tar.gz"},
		{Name: "owner/d", Version: "v1.0.0", Source: "d.tar.gz"},
	}
	if err := service.Install(packages); err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if fetcher.maxInflight < 2 {
		t.Fatalf("max concurrent downloads = %d, want at least 2", fetcher.maxInflight)
	}
}

func TestInstallReportsConcurrentFailuresInInputOrder(t *testing.T) {
	isolateTestHome(t)
	service := PackageInstaller{
		Fetcher:     installerFetcher{},
		InstallPath: t.TempDir(),
		Concurrency: 4,
		NewArchiver: func(_, _ string) pkg.Archiver {
			return &failingNameArchiver{failFor: map[string]bool{"b": true, "d": true}}
		},
	}

	packages := []*pkg.Package{
		{Name: "owner/a", Version: "v1.0.0", Source: "a.tar.gz"},
		{Name: "owner/b", Version: "v1.0.0", Source: "b.tar.gz"},
		{Name: "owner/c", Version: "v1.0.0", Source: "c.tar.gz"},
		{Name: "owner/d", Version: "v1.0.0", Source: "d.tar.gz"},
	}
	err := service.Install(packages)
	if err == nil {
		t.Fatal("expected the failing packages to be reported")
	}
	message := err.Error()
	first := strings.Index(message, "owner/b")
	second := strings.Index(message, "owner/d")
	if first < 0 || second < 0 {
		t.Fatalf("error = %q, want both failing packages", message)
	}
	if first > second {
		t.Fatalf("failures are not in input order: %q", message)
	}
}

func TestInstallConcurrentAtomicRestoresOnFailure(t *testing.T) {
	isolateTestHome(t)
	installPath := t.TempDir()
	existing := filepath.Join(installPath, platform.ExecutableName("a"))
	if err := os.WriteFile(existing, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}

	service := PackageInstaller{
		Fetcher:     installerFetcher{},
		InstallPath: installPath,
		Concurrency: 3,
		Atomic:      true,
		NewArchiver: func(_, _ string) pkg.Archiver {
			return &failingNameArchiver{failFor: map[string]bool{"b": true}}
		},
	}

	packages := []*pkg.Package{
		{Name: "owner/a", Version: "v1.0.0", Source: "a.tar.gz"},
		{Name: "owner/b", Version: "v1.0.0", Source: "b.tar.gz"},
	}
	if err := service.Install(packages); err == nil {
		t.Fatal("expected the failing package to be reported")
	}

	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("pre-existing binary disappeared after rollback: %v", err)
	}
	if string(got) != "previous" {
		t.Fatalf("binary after rollback = %q, want previous", got)
	}
	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(packagesDir, "a-v1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("extract directory created during the failed install was not removed: %v", err)
	}
}

func TestInstallGroupsSerializeSameTargetName(t *testing.T) {
	groups := installGroups([]*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0"},
		{Name: "other/tool", Version: "v2.0.0"},
		{Name: "owner/other", Version: "v1.0.0"},
		nil,
		{Name: "owner/renamed", Version: "v1.0.0", BinName: "tool"},
	})

	if len(groups) != 3 {
		t.Fatalf("groups = %v, want 3 groups", groups)
	}
	if len(groups[0]) != 3 || groups[0][0] != 0 || groups[0][1] != 1 || groups[0][2] != 4 {
		t.Fatalf("first group = %v, want the three tool packages in input order", groups[0])
	}
	if len(groups[1]) != 1 || groups[1][0] != 2 {
		t.Fatalf("second group = %v, want owner/other alone", groups[1])
	}
}

func TestPrefetchCacheForwardsOptionalInterfaces(t *testing.T) {
	fetcher := &pinnedMetadataFetcher{}
	cache := &prefetchCache{underlying: fetcher, cache: map[string]*pkg.Package{}}

	if _, err := cache.GetMetadataAt("owner/app", "v1.2.3"); err != nil {
		t.Fatalf("GetMetadataAt failed: %v", err)
	}
	if fetcher.pin != "owner/app@v1.2.3" {
		t.Fatalf("underlying pin = %q, want owner/app@v1.2.3", fetcher.pin)
	}
	if _, err := cache.GetMetadataMatching("owner/app", "^1.0.0"); err != nil {
		t.Fatalf("GetMetadataMatching failed: %v", err)
	}
	if fetcher.constraint != "owner/app|^1.0.0" {
		t.Fatalf("underlying constraint = %q, want owner/app|^1.0.0", fetcher.constraint)
	}
}

type pinnedMetadataFetcher struct {
	pin        string
	constraint string
}

func (f *pinnedMetadataFetcher) GetMetadata(name string) (*pkg.Package, error) {
	return &pkg.Package{Name: name, Version: "v2.0.0"}, nil
}

func (f *pinnedMetadataFetcher) GetMetadataAt(name, version string) (*pkg.Package, error) {
	f.pin = name + "@" + version
	return &pkg.Package{Name: name, Version: version}, nil
}

func (f *pinnedMetadataFetcher) GetMetadataMatching(name, constraint string) (*pkg.Package, error) {
	f.constraint = name + "|" + constraint
	return &pkg.Package{Name: name, Version: "v1.9.0"}, nil
}

func TestInstallGroupsMergeBaseNameAndBinNameKeys(t *testing.T) {
	groups := installGroups([]*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", BinName: "mytool"},
		{Name: "other/tool", Version: "v1.0.0"},
		{Name: "third/mytool", Version: "v1.0.0", BinName: "thirdtool"},
	})

	if len(groups) != 1 || len(groups[0]) != 3 {
		t.Fatalf("groups = %v, want one group sharing the base name or binary name", groups)
	}
}
