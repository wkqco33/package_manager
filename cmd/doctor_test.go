package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/platform"
)

func doctorTestDeps(t *testing.T, installPath string) (doctorDeps, string) {
	t.Helper()
	configDir := filepath.Join(t.TempDir(), "config")
	packagesDir := filepath.Join(configDir, "packages")
	deps := doctorDeps{
		LoadConfig: func() (*config.Config, error) {
			return &config.Config{RegistryURL: "https://api.github.com", AuthToken: "token", InstallPath: installPath}, nil
		},
		GetPackagesDir: func() (string, error) { return packagesDir, nil },
		GetCacheDir:    func() (string, error) { return filepath.Join(t.TempDir(), "cache"), nil },
		GetPaths: func() (*platform.Paths, error) {
			return &platform.Paths{ConfigDir: configDir, BinDir: installPath, PackageDir: packagesDir}, nil
		},
	}
	return deps, configDir
}

func TestRunDoctorReportsMissingInstallPathWithoutFix(t *testing.T) {
	installPath := filepath.Join(t.TempDir(), "bin")
	deps, _ := doctorTestDeps(t, installPath)

	var out strings.Builder
	err := runDoctor(deps, false, &out)
	if err == nil {
		t.Fatal("expected a missing install path to be reported as a failure")
	}
	if !strings.Contains(out.String(), "FAIL install path") {
		t.Fatalf("output = %q, want the install path failure", out.String())
	}
	if _, statErr := os.Stat(installPath); !os.IsNotExist(statErr) {
		t.Fatalf("install path was created without --fix: %v", statErr)
	}
}

func TestRunDoctorFixCreatesMissingDirectories(t *testing.T) {
	installPath := filepath.Join(t.TempDir(), "bin")
	deps, _ := doctorTestDeps(t, installPath)

	var out strings.Builder
	if err := runDoctor(deps, true, &out); err != nil {
		t.Fatalf("runDoctor --fix failed: %v\n%s", err, out.String())
	}
	info, err := os.Stat(installPath)
	if err != nil || !info.IsDir() {
		t.Fatalf("install path was not created: %v", err)
	}
	if !strings.Contains(out.String(), "FIX  install path 생성") {
		t.Fatalf("output = %q, want the fix notice", out.String())
	}
	packagesDir, err := deps.GetPackagesDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(packagesDir); err != nil {
		t.Fatalf("packages directory was not created: %v", err)
	}
}

func TestRunDoctorFixTightensConfigPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	installPath := t.TempDir()
	deps, configDir := doctorTestDeps(t, installPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte("registry_url: https://api.github.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	packagesDir, err := deps.GetPackagesDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(packagesDir, 0755); err != nil {
		t.Fatal(err)
	}

	var warnOut strings.Builder
	if err := runDoctor(deps, false, &warnOut); err != nil {
		t.Fatalf("runDoctor reported a failure for loose permissions: %v", err)
	}
	if !strings.Contains(warnOut.String(), "WARN config.yaml 권한이 열려 있습니다") {
		t.Fatalf("output = %q, want a permission warning", warnOut.String())
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("mode changed without --fix: %o", info.Mode().Perm())
	}

	var fixOut strings.Builder
	if err := runDoctor(deps, true, &fixOut); err != nil {
		t.Fatalf("runDoctor --fix failed: %v", err)
	}
	info, err = os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config.yaml mode = %o, want 600 after --fix", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("config dir mode = %o, want 700 after --fix", dirInfo.Mode().Perm())
	}
}

func TestRunDoctorCountsMissingPackagesDirectoryAsFailure(t *testing.T) {
	installPath := t.TempDir()
	deps, configDir := doctorTestDeps(t, installPath)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := runDoctor(deps, false, &out); err == nil {
		t.Fatalf("expected a missing packages directory to fail the diagnosis:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "FAIL packages path") {
		t.Fatalf("output = %q, want the packages path failure", out.String())
	}
}

func TestRunDoctorPrintsInstallPathOnSuccess(t *testing.T) {
	installPath := t.TempDir()
	deps, _ := doctorTestDeps(t, installPath)

	var out strings.Builder
	if err := runDoctor(deps, true, &out); err != nil {
		t.Fatalf("runDoctor --fix failed: %v", err)
	}
	if !strings.Contains(out.String(), "OK   install path: "+installPath) {
		t.Fatalf("output = %q, want the install path OK line", out.String())
	}
}
