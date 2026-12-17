package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActiveDirFromLinkTarget(t *testing.T) {
	packagesDir := filepath.Join("home", ".config", "ppm", "packages")

	// Link pointing inside packagesDir -> returns the direct child directory name
	inside := filepath.Join(packagesDir, "repo-v1.0.0", "repo")
	if got := activeDirFromLinkTarget(packagesDir, inside); got != "repo-v1.0.0" {
		t.Errorf("내부 링크 대상에서 repo-v1.0.0을 기대했으나 %q", got)
	}

	// Link pointing outside packagesDir -> empty string
	outside := filepath.Join("home", "other", "bin", "repo")
	if got := activeDirFromLinkTarget(packagesDir, outside); got != "" {
		t.Errorf("외부 링크 대상에서 빈 문자열을 기대했으나 %q", got)
	}
}

func TestHashFileAndDirContainsMatchingFile(t *testing.T) {
	// Create the installed binary (original)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "installed")
	content := []byte("identical-binary-content")
	if err := os.WriteFile(srcFile, content, 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(srcFile)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := hashFile(srcFile)
	if err != nil {
		t.Fatalf("hashFile failed: %v", err)
	}

	// Package dir with an identical-content file (in a nested dir) -> match
	matchDir := t.TempDir()
	nested := filepath.Join(matchDir, "sub")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "renamed"), content, 0644); err != nil {
		t.Fatal(err)
	}
	if !dirContainsMatchingFile(matchDir, info.Size(), hash) {
		t.Error("동일 내용 파일을 가진 디렉터리는 매칭되어야 합니다")
	}

	// Directory with only a different-content file -> no match
	noMatchDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(noMatchDir, "other"), []byte("different content!!"), 0644); err != nil {
		t.Fatal(err)
	}
	if dirContainsMatchingFile(noMatchDir, info.Size(), hash) {
		t.Error("다른 내용 디렉터리는 매칭되지 않아야 합니다")
	}
}

// writeVersionDir creates a version directory and binary of the given content under packagesDir.
func writeVersionDir(t *testing.T, packagesDir, dirName, content string) {
	t.Helper()
	dir := filepath.Join(packagesDir, dirName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "repo"), []byte(content), 0755); err != nil {
		t.Fatal(err)
	}
}

// TestCollectActiveDirs_Copy verifies that in the Windows copy scenario (no symlink)
// only the version matching the installed binary content is detected as active.
// (Previous bug: readlink-only logic failed to find the active version on Windows and deleted all)
func TestCollectActiveDirs_Copy(t *testing.T) {
	packagesDir := t.TempDir()
	writeVersionDir(t, packagesDir, "repo-v1.0.0", "current-binary")
	writeVersionDir(t, packagesDir, "repo-v0.9.0", "old-binary")

	// Place a copy of the current version binary in installPath
	installPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(installPath, "repo"), []byte("current-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	pkgEntries, err := os.ReadDir(packagesDir)
	if err != nil {
		t.Fatal(err)
	}

	active := collectActiveDirs(packagesDir, installPath, pkgEntries)
	if !active["repo-v1.0.0"] {
		t.Error("현재 설치된 버전(repo-v1.0.0)이 활성으로 감지되어야 합니다")
	}
	if active["repo-v0.9.0"] {
		t.Error("구버전(repo-v0.9.0)은 활성이 아니어야 합니다")
	}
}

// TestPerformCleanUnused_PreservesActiveVersion end-to-end verifies that clean keeps
// the active version and deletes only older versions.
func TestPerformCleanUnused_PreservesActiveVersion(t *testing.T) {
	packagesDir := t.TempDir()
	writeVersionDir(t, packagesDir, "repo-v1.0.0", "current-binary")
	writeVersionDir(t, packagesDir, "repo-v0.9.0", "old-binary")

	installPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(installPath, "repo"), []byte("current-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	performCleanUnused(packagesDir, installPath)

	if _, err := os.Stat(filepath.Join(packagesDir, "repo-v1.0.0")); err != nil {
		t.Errorf("활성 버전이 보존되어야 합니다: %v", err)
	}
	if _, err := os.Stat(filepath.Join(packagesDir, "repo-v0.9.0")); !os.IsNotExist(err) {
		t.Error("구버전이 삭제되어야 합니다")
	}
}

// TestCollectActiveDirs_Symlink verifies the Unix symlink scenario.
func TestCollectActiveDirs_Symlink(t *testing.T) {
	packagesDir := t.TempDir()
	writeVersionDir(t, packagesDir, "repo-v1.0.0", "current-binary")
	writeVersionDir(t, packagesDir, "repo-v0.9.0", "old-binary")

	installPath := t.TempDir()
	linkPath := filepath.Join(installPath, "repo")
	target := filepath.Join(packagesDir, "repo-v1.0.0", "repo")
	if err := os.Symlink(target, linkPath); err != nil {
		// Skip when symlink creation is not permitted (e.g. Windows)
		t.Skipf("심볼릭 링크를 생성할 수 없어 건너뜁니다: %v", err)
	}

	pkgEntries, err := os.ReadDir(packagesDir)
	if err != nil {
		t.Fatal(err)
	}

	active := collectActiveDirs(packagesDir, installPath, pkgEntries)
	if !active["repo-v1.0.0"] {
		t.Error("심볼릭 링크가 가리키는 버전이 활성으로 감지되어야 합니다")
	}
	if active["repo-v0.9.0"] {
		t.Error("구버전은 활성이 아니어야 합니다")
	}
}
