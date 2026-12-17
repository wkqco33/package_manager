package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/pkg"
)

type installerFetcher struct{}

func (installerFetcher) GetMetadata(string) (*pkg.Package, error) { return nil, nil }

func (installerFetcher) DownloadSource(*pkg.Package) (io.ReadCloser, int64, error) {
	return io.NopCloser(strings.NewReader("archive")), int64(len("archive")), nil
}

type installerArchiver struct {
	extracted bool
	linked    bool
}

func (a *installerArchiver) Extract(_ io.Reader, dest string) error {
	a.extracted = true
	return os.MkdirAll(dest, 0755)
}

func (a *installerArchiver) Link(_, _, _ string) error {
	a.linked = true
	return nil
}

func TestPackageInstallerRequiresDependencies(t *testing.T) {
	service := PackageInstaller{}
	if err := service.Install(nil); err == nil {
		t.Fatal("expected missing fetcher error")
	}

	service.Fetcher = installerFetcher{}
	if err := service.Install(nil); err == nil {
		t.Fatal("expected missing archiver factory error")
	}
}

// isolateTestHome isolates all path environment variables so each test uses a temporary home.
// platform.GetPaths() prefers explicit paths like APPDATA, LOCALAPPDATA, PPM_CONFIG_DIR,
// and XDG_CONFIG_HOME over HOME, so APPDATA and LOCALAPPDATA point under the temp home
// and the rest are cleared. Otherwise, on CI runners where those are set, all tests
// share the real home and cache directories and interfere by execution order.
// (LOCALAPPDATA stays set; clearing it hides GOCACHE from the Go toolchain.)
func isolateTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	for _, name := range []string{
		"PPM_CONFIG_DIR",
		"PPM_INSTALL_DIR",
		"PPM_CACHE_DIR",
		"XDG_CONFIG_HOME",
		"XDG_CACHE_HOME",
	} {
		t.Setenv(name, "")
	}
	return home
}

func TestPackageInstallerCreatesArchiverAndInstallsInOrder(t *testing.T) {
	isolateTestHome(t)

	var names []string
	archivers := make(map[string]*installerArchiver)
	service := PackageInstaller{
		Fetcher:     installerFetcher{},
		InstallPath: t.TempDir(),
		NewArchiver: func(source, binName string) pkg.Archiver {
			names = append(names, source+":"+binName)
			archiver := &installerArchiver{}
			archivers[binName] = archiver
			return archiver
		},
	}

	packages := []*pkg.Package{
		{Name: "owner/first", Version: "v1.0.0", Source: "first.tar.gz"},
		{Name: "owner/second", Version: "v1.0.0", Source: "second.tar.gz", BinName: "second-bin"},
	}
	if err := service.Install(packages); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	wantNames := []string{"first.tar.gz:first", "second.tar.gz:second-bin"}
	if len(names) != len(wantNames) || names[0] != wantNames[0] || names[1] != wantNames[1] {
		t.Fatalf("archiver factory calls = %v, want %v", names, wantNames)
	}
	for name, archiver := range archivers {
		if !archiver.extracted || !archiver.linked {
			t.Errorf("archiver for %s was not used for extraction and linking", name)
		}
	}
}
