package pkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/config"
)

// When the source tarball fallback is rejected, the message must show the detected
// platform and available asset list so users do not mistake it for an auth error.
func TestInstallWithPackageOptionsRejectsSourceFallbackWithPlatformDiagnostics(t *testing.T) {
	setupTempHome(t)

	p := &Package{
		Name:           "owner/tool",
		Version:        "v0.2.0",
		Source:         "https://example.test/source.tar.gz",
		SourceFallback: true,
		AssetDiagnostics: &AssetDiagnostics{
			Platform:  "darwin/arm64",
			Available: []string{"tool_darwin_amd64.tar.gz", "tool_linux_amd64.tar.gz"},
		},
	}
	archiver := &MockArchiver{}

	err := InstallWithPackageOptions(p, &MockFetcher{pkg: p}, archiver, t.TempDir(), InstallOptions{})
	if err == nil {
		t.Fatal("expected source fallback to be rejected")
	}

	var appErr *apperr.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperr.CodeArchive {
		t.Fatalf("error = %v, want ARCHIVE_ERROR", err)
	}
	msg := err.Error()
	for _, want := range []string{"darwin/arm64", "tool_darwin_amd64.tar.gz", "tool_linux_amd64.tar.gz", "--from-source"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error message %q must mention %q", msg, want)
		}
	}
	if archiver.extracted {
		t.Error("no archive should be extracted when the guard rejects the install")
	}
}

// Even without diagnostics (for example a ppm.lock based install), the failure
// reason and remediation must still be reported.
func TestInstallWithPackageOptionsRejectsSourceFallbackWithoutDiagnostics(t *testing.T) {
	setupTempHome(t)

	p := &Package{Name: "owner/tool", Version: "v1.0.0", Source: "https://example.test/source.tar.gz", SourceFallback: true}
	err := InstallWithPackageOptions(p, &MockFetcher{pkg: p}, &MockArchiver{}, t.TempDir(), InstallOptions{})
	if err == nil {
		t.Fatal("expected source fallback to be rejected")
	}
	for _, want := range []string{"owner/tool", "v1.0.0", "--from-source"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error message %q must mention %q", err.Error(), want)
		}
	}
}

func TestSourceFallbackMessageTruncatesLongAssetList(t *testing.T) {
	available := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		available = append(available, fmt.Sprintf("tool_%02d.tar.gz", i))
	}
	p := &Package{
		Name:             "owner/tool",
		Version:          "v1.0.0",
		Source:           "https://example.test/source.tar.gz",
		SourceFallback:   true,
		AssetDiagnostics: &AssetDiagnostics{Platform: "linux/amd64", Available: available},
	}

	msg := sourceFallbackMessage(p)
	if !strings.Contains(msg, "tool_00.tar.gz") {
		t.Errorf("message %q must list the first asset", msg)
	}
	if !strings.Contains(msg, "외 2개") {
		t.Errorf("message %q must summarise the omitted assets", msg)
	}
	if strings.Contains(msg, "tool_11.tar.gz") {
		t.Errorf("message %q must not list omitted assets", msg)
	}
}

func TestSourceFallbackMessageWithoutInstallableAssets(t *testing.T) {
	p := &Package{
		Name:             "owner/tool",
		Version:          "v1.0.0",
		Source:           "https://example.test/source.tar.gz",
		SourceFallback:   true,
		AssetDiagnostics: &AssetDiagnostics{Platform: "windows/amd64", Available: nil},
	}

	msg := sourceFallbackMessage(p)
	if !strings.Contains(msg, "windows/amd64") {
		t.Errorf("message %q must mention the detected platform", msg)
	}
	if !strings.Contains(msg, "--from-source") {
		t.Errorf("message %q must mention --from-source", msg)
	}
}

// Release asset selection diagnostics must not be stored in ppm-meta.json or ppm.lock.
func TestAssetDiagnosticsAreNotSerialized(t *testing.T) {
	p := &Package{
		Name:             "owner/tool",
		Version:          "v1.0.0",
		Source:           "https://example.test/tool.tar.gz",
		SourceFallback:   true,
		AssetDiagnostics: &AssetDiagnostics{Platform: "darwin/arm64", Available: []string{"tool_darwin_amd64.tar.gz"}},
	}

	jsonData, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	yamlData, err := yaml.Marshal(p)
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	for name, data := range map[string][]byte{"json": jsonData, "yaml": yamlData} {
		if strings.Contains(string(data), "tool_darwin_amd64.tar.gz") {
			t.Errorf("%s output must not persist asset diagnostics: %s", name, data)
		}
	}
}

// Even with diagnostics present, installation continues when the option allows source builds.
func TestInstallWithPackageOptionsAllowsSourceFallbackWhenEnabled(t *testing.T) {
	setupTempHome(t)

	p := &Package{
		Name:             "owner/tool",
		Version:          "v1.0.0",
		Source:           "https://example.test/source.tar.gz",
		SourceFallback:   true,
		AssetDiagnostics: &AssetDiagnostics{Platform: "darwin/arm64", Available: []string{"tool_darwin_amd64.tar.gz"}},
	}
	archiver := &MockArchiver{}

	if err := InstallWithPackageOptions(p, &MockFetcher{pkg: p}, archiver, t.TempDir(), InstallOptions{AllowSourceBuild: true}); err != nil {
		t.Fatalf("InstallWithPackageOptions with AllowSourceBuild failed: %v", err)
	}
	if !archiver.extracted || !archiver.linked {
		t.Error("source fallback install must extract and link the archive")
	}
}

// setupTempHome must use a per-test temporary home instead of the real user home.
// If that isolation breaks on a CI runner with XDG_CONFIG_HOME/PPM_CONFIG_DIR set,
// every test shares the runner's real packages directory and fails by execution order.
func TestSetupTempHomeIsolatesPackageDirectory(t *testing.T) {
	home := setupTempHome(t)

	packagesDir, err := config.GetPackagesDir()
	if err != nil {
		t.Fatalf("GetPackagesDir() error = %v", err)
	}
	if !strings.HasPrefix(packagesDir, home) {
		t.Errorf("packages dir %q must be under the isolated home %q", packagesDir, home)
	}

	cacheDir, err := config.GetCacheDir()
	if err != nil {
		t.Fatalf("GetCacheDir() error = %v", err)
	}
	if !strings.HasPrefix(cacheDir, home) {
		t.Errorf("cache dir %q must be under the isolated home %q", cacheDir, home)
	}
}
