package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/platform"
)

type failingArchiver struct{}

func (failingArchiver) Extract(io.Reader, string) error { return errors.New("extract failed") }
func (failingArchiver) Link(string, string, string) error {
	return errors.New("link failed")
}

func TestInstallRollbackRestoresReplacedFilesAndRemovesNewDirs(t *testing.T) {
	isolateTestHome(t)
	installPath := t.TempDir()
	target := filepath.Join(installPath, platform.ExecutableName("existing"))
	if err := os.WriteFile(target, []byte("v1"), 0755); err != nil {
		t.Fatal(err)
	}

	packages := []*pkg.Package{
		{Name: "owner/existing", Version: "v2", Source: "existing.tar.gz"},
		{Name: "owner/added", Version: "v1", Source: "added.tar.gz"},
	}
	rollback, err := newInstallRollback(packages, installPath)
	if err != nil {
		t.Fatalf("newInstallRollback failed: %v", err)
	}

	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		t.Fatal(err)
	}
	addedDir := filepath.Join(packagesDir, "added-v1")

	// Simulate a half-applied install: the existing binary is replaced and a new
	// package directory is created before the second package fails.
	if err := os.WriteFile(target, []byte("v2"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(addedDir, 0755); err != nil {
		t.Fatal(err)
	}

	rollback.Restore()

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("restored binary missing: %v", err)
	}
	if string(got) != "v1" {
		t.Fatalf("restored content = %q, want v1", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0755 {
			t.Fatalf("restored mode = %o, want 755", info.Mode().Perm())
		}
	}
	if _, err := os.Stat(addedDir); !os.IsNotExist(err) {
		t.Fatalf("new package directory was not removed: %v", err)
	}
}

func TestInstallRollbackRemovesFileCreatedDuringInstall(t *testing.T) {
	isolateTestHome(t)
	installPath := t.TempDir()
	target := filepath.Join(installPath, platform.ExecutableName("fresh"))

	rollback, err := newInstallRollback([]*pkg.Package{{Name: "owner/fresh", Version: "v1", Source: "fresh.tar.gz"}}, installPath)
	if err != nil {
		t.Fatalf("newInstallRollback failed: %v", err)
	}
	if err := os.WriteFile(target, []byte("new"), 0755); err != nil {
		t.Fatal(err)
	}

	rollback.Restore()

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("binary created during a failed install was not removed: %v", err)
	}
}

func TestInstallRollbackRestoresSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	isolateTestHome(t)
	installPath := t.TempDir()
	target := filepath.Join(installPath, platform.ExecutableName("linked"))
	original := filepath.Join(t.TempDir(), "original")
	if err := os.WriteFile(original, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, target); err != nil {
		t.Fatal(err)
	}

	rollback, err := newInstallRollback([]*pkg.Package{{Name: "owner/linked", Version: "v1", Source: "linked.tar.gz"}}, installPath)
	if err != nil {
		t.Fatalf("newInstallRollback failed: %v", err)
	}
	// Replace the link with a regular file, which is what a reinstall does.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("replaced"), 0755); err != nil {
		t.Fatal(err)
	}

	rollback.Restore()

	link, err := os.Readlink(target)
	if err != nil {
		t.Fatalf("symlink was not restored: %v", err)
	}
	if link != original {
		t.Fatalf("restored symlink = %q, want %q", link, original)
	}
	content, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "original" {
		t.Fatalf("link target content = %q, want original", content)
	}
}

func TestInstallAtomicRestoresBinaryWhenInstallFails(t *testing.T) {
	isolateTestHome(t)
	installPath := t.TempDir()
	target := filepath.Join(installPath, platform.ExecutableName("existing"))
	if err := os.WriteFile(target, []byte("v1"), 0755); err != nil {
		t.Fatal(err)
	}

	service := PackageInstaller{
		Fetcher:     installerFetcher{},
		InstallPath: installPath,
		Atomic:      true,
		NewArchiver: func(_, _ string) pkg.Archiver { return failingArchiver{} },
	}

	err := service.Install([]*pkg.Package{{Name: "owner/existing", Version: "v2", Source: "existing.tar.gz"}})
	if err == nil {
		t.Fatal("expected the failed extraction to be reported")
	}

	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("binary missing after failed atomic install: %v", readErr)
	}
	if string(got) != "v1" {
		t.Fatalf("binary after failed atomic install = %q, want v1", got)
	}
}
