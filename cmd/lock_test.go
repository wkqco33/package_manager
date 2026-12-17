package cmd

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/lockfile"
	"github.com/wkqco33/package_manager/internal/pkg"
)

type lockVerifyFetcher struct {
	byPin map[string]*pkg.Package
	err   error
}

func (f *lockVerifyFetcher) GetMetadata(string) (*pkg.Package, error) {
	return nil, errors.New("latest metadata must not be used by lock verification")
}

func (f *lockVerifyFetcher) GetMetadataAt(name, version string) (*pkg.Package, error) {
	if f.err != nil {
		return nil, f.err
	}
	if p, ok := f.byPin[name+"@"+version]; ok {
		return p, nil
	}
	return nil, errors.New("release tag not found")
}

func TestVerifyLockFileReportsMatchingEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	checksum := strings.Repeat("a", 64)
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz", Checksum: checksum},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{
		"owner/tool@v1.0.0": {Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz", Checksum: checksum},
	}}

	var out strings.Builder
	if err := verifyLockFile(path, fetcher, &out); err != nil {
		t.Fatalf("verifyLockFile failed: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "OK   owner/tool v1.0.0") {
		t.Fatalf("output = %q, want an OK line", out.String())
	}
}

func TestVerifyLockFileDetectsChecksumMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz", Checksum: strings.Repeat("a", 64)},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{
		"owner/tool@v1.0.0": {Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz", Checksum: strings.Repeat("b", 64)},
	}}

	var out strings.Builder
	err := verifyLockFile(path, fetcher, &out)
	if err == nil || !strings.Contains(err.Error(), "1개 패키지") {
		t.Fatalf("error = %v, want a lock verification failure", err)
	}
	if !strings.Contains(out.String(), "FAIL owner/tool@v1.0.0: 체크섬 불일치") {
		t.Fatalf("output = %q, want the mismatch report", out.String())
	}
}

func TestVerifyLockFileReportsMissingRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v9.9.9", Source: "tool.tar.gz"},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{}}

	var out strings.Builder
	if err := verifyLockFile(path, fetcher, &out); err == nil {
		t.Fatal("expected a missing release to fail verification")
	}
	if !strings.Contains(out.String(), "FAIL owner/tool@v9.9.9") {
		t.Fatalf("output = %q, want the missing release report", out.String())
	}
}

func TestVerifyLockFileWarnsWhenChecksumIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz"},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{
		"owner/tool@v1.0.0": {Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz"},
	}}

	var out strings.Builder
	if err := verifyLockFile(path, fetcher, &out); err != nil {
		t.Fatalf("verifyLockFile failed: %v", err)
	}
	if !strings.Contains(out.String(), "WARN owner/tool@v1.0.0") {
		t.Fatalf("output = %q, want a warning about the missing checksum", out.String())
	}
}

func TestVerifyLockFileFailsWhenRegistryHasNoChecksum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz", Checksum: strings.Repeat("a", 64)},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{
		"owner/tool@v1.0.0": {Name: "owner/tool", Version: "v1.0.0", Source: "tool.tar.gz"},
	}}

	var out strings.Builder
	if err := verifyLockFile(path, fetcher, &out); err == nil {
		t.Fatalf("expected a lock checksum without a registry checksum to fail:\n%s", out.String())
	}
}

func TestVerifyLockFileDetectsSourceMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ppm.lock")
	if err := lockfile.Save(path, []*pkg.Package{
		{Name: "owner/tool", Version: "v1.0.0", Source: "https://evil.example.com/tool.tar.gz"},
	}); err != nil {
		t.Fatal(err)
	}
	fetcher := &lockVerifyFetcher{byPin: map[string]*pkg.Package{
		"owner/tool@v1.0.0": {Name: "owner/tool", Version: "v1.0.0", Source: "https://github.com/owner/tool/releases/download/v1.0.0/tool.tar.gz"},
	}}

	var out strings.Builder
	if err := verifyLockFile(path, fetcher, &out); err == nil {
		t.Fatalf("expected a source URL mismatch to fail:\n%s", out.String())
	}
}
