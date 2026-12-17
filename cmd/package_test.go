package cmd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/manifest"
)

func TestPackageCommandShowsGuide(t *testing.T) {
	// Verify output when PackageGuide is set
	origGuide := PackageGuide
	defer func() { PackageGuide = origGuide }()

	testGuideContent := "# 테스트 패키지 가이드 내용입니다."
	PackageGuide = testGuideContent

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("Pipe error = %v", err)
	}
	origStdout := os.Stdout
	os.Stdout = w

	execErr := ExecuteArgs([]string{"package"})

	w.Close()
	os.Stdout = origStdout

	if execErr != nil {
		t.Fatalf("ExecuteArgs(package) error = %v", execErr)
	}

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	output := buf.String()

	if !strings.Contains(output, testGuideContent) {
		t.Errorf("output = %q, want contains %q", output, testGuideContent)
	}
}

func TestPackageInitCommandCreatesPpmJson(t *testing.T) {
	tempDir := t.TempDir()
	targetProject := filepath.Join(tempDir, "sample-project")
	if err := os.MkdirAll(targetProject, 0755); err != nil {
		t.Fatalf("MkdirAll error = %v", err)
	}

	err := ExecuteArgs([]string{
		"package", "init", targetProject,
		"--bin-name", "sample-bin",
		"--description", "샘플 프로젝트 설명",
		"--author", "개발자",
		"--homepage", "https://github.com/org/sample",
	})
	if err != nil {
		t.Fatalf("package init error = %v", err)
	}

	manifestPath := filepath.Join(targetProject, "ppm.json")
	m, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("failed to load created ppm.json: %v", err)
	}

	if m.BinName != "sample-bin" {
		t.Errorf("BinName = %q, want 'sample-bin'", m.BinName)
	}
	if m.Description != "샘플 프로젝트 설명" {
		t.Errorf("Description = %q, want '샘플 프로젝트 설명'", m.Description)
	}
	if m.Author != "개발자" {
		t.Errorf("Author = %q, want '개발자'", m.Author)
	}
	if m.Homepage != "https://github.com/org/sample" {
		t.Errorf("Homepage = %q, want 'https://github.com/org/sample'", m.Homepage)
	}
}

func TestPackageInitCommandRejectsExistingWithoutForce(t *testing.T) {
	tempDir := t.TempDir()
	manifestPath := filepath.Join(tempDir, "ppm.json")
	if err := os.WriteFile(manifestPath, []byte("{}"), 0644); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	err := ExecuteArgs([]string{"package", "init", tempDir})
	if err == nil {
		t.Fatal("expected error when ppm.json already exists without --force")
	}

	// With --force
	err = ExecuteArgs([]string{"package", "init", tempDir, "--force", "--bin-name", "overwritten-bin"})
	if err != nil {
		t.Fatalf("expected success with --force, got: %v", err)
	}

	m, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("failed to load overwritten ppm.json: %v", err)
	}
	if m.BinName != "overwritten-bin" {
		t.Errorf("BinName = %q, want 'overwritten-bin'", m.BinName)
	}
}

func TestPackageValidateCommand(t *testing.T) {
	tempDir := t.TempDir()
	validPath := filepath.Join(tempDir, "valid.json")
	invalidPath := filepath.Join(tempDir, "invalid.json")

	validM := manifest.Manifest{
		BinName:     "tool",
		Description: "valid",
	}
	if err := validM.Save(validPath); err != nil {
		t.Fatalf("Save valid manifest error = %v", err)
	}

	if err := os.WriteFile(invalidPath, []byte(`{"description": "no bin name"}`), 0644); err != nil {
		t.Fatalf("WriteFile invalid manifest error = %v", err)
	}

	if err := ExecuteArgs([]string{"package", "validate", validPath}); err != nil {
		t.Errorf("expected package validate on valid manifest to succeed, got: %v", err)
	}

	if err := ExecuteArgs([]string{"package", "validate", invalidPath}); err == nil {
		t.Error("expected package validate on invalid manifest to fail, got nil")
	}
}

func TestPackageKeygenCreatesRestrictedPrivateKey(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "signing.key")

	if err := ExecuteArgs([]string{"package", "keygen", "--out", keyPath}); err != nil {
		t.Fatalf("package keygen error = %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("private key file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("private key mode = %o, want 600", info.Mode().Perm())
	}
	if err := ExecuteArgs([]string{"package", "keygen", "--out", keyPath}); err == nil {
		t.Fatal("expected keygen to refuse an existing key without --force")
	}
	if err := ExecuteArgs([]string{"package", "keygen", "--out", keyPath, "--force"}); err != nil {
		t.Fatalf("package keygen --force error = %v", err)
	}
}

func TestPackageSignCreatesChecksumAndSignature(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "signing.key")
	if err := ExecuteArgs([]string{"package", "keygen", "--out", keyPath}); err != nil {
		t.Fatalf("package keygen error = %v", err)
	}
	archivePath := filepath.Join(dir, "tool_linux_amd64.tar.gz")
	content := []byte("release archive payload")
	if err := os.WriteFile(archivePath, content, 0644); err != nil {
		t.Fatal(err)
	}

	if err := ExecuteArgs([]string{"package", "sign", archivePath, "--key", keyPath}); err != nil {
		t.Fatalf("package sign error = %v", err)
	}

	checksumData, err := os.ReadFile(archivePath + ".sha256")
	if err != nil {
		t.Fatalf("checksum sidecar missing: %v", err)
	}
	sum := sha256.Sum256(content)
	if !strings.HasPrefix(string(checksumData), hex.EncodeToString(sum[:])) {
		t.Fatalf("checksum sidecar = %q, want the archive digest", checksumData)
	}
	signatureData, err := os.ReadFile(archivePath + ".sig")
	if err != nil {
		t.Fatalf("signature sidecar missing: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signatureData)))
	if err != nil || len(decoded) != ed25519.SignatureSize {
		t.Fatalf("signature sidecar = %q, want a %d byte base64 signature", signatureData, ed25519.SignatureSize)
	}
}

func TestPackageSignRequiresExistingKey(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "tool.tar.gz")
	if err := os.WriteFile(archivePath, []byte("payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ExecuteArgs([]string{"package", "sign", archivePath, "--key", filepath.Join(t.TempDir(), "missing.key")}); err == nil {
		t.Fatal("expected signing without a key file to fail")
	}
}

func TestPackageKeygenRejectsSymlinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "real.key")
	linkPath := filepath.Join(dir, "link.key")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatal(err)
	}

	if err := ExecuteArgs([]string{"package", "keygen", "--out", linkPath, "--force"}); err == nil {
		t.Fatal("expected keygen to reject a symlink target")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("symlink target was overwritten: %q", data)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ppm-key-") {
			t.Fatalf("temp key file left behind: %s", entry.Name())
		}
	}
}
