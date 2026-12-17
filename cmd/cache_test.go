package cmd

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCacheFile(t *testing.T, dir, name string, size int, modTime time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPruneCacheRemovesFilesOlderThanThreshold(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := writeCacheFile(t, dir, "old.tar.gz", 10, now.Add(-72*time.Hour))
	fresh := writeCacheFile(t, dir, "fresh.tar.gz", 10, now.Add(-time.Hour))

	removed, freed, err := pruneCache(dir, now, 24*time.Hour, 0)
	if err != nil {
		t.Fatalf("pruneCache failed: %v", err)
	}
	if removed != 1 || freed != 10 {
		t.Fatalf("removed=%d freed=%d, want 1 file / 10 bytes", removed, freed)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old cache file still present: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh cache file was removed: %v", err)
	}
}

func TestPruneCacheEnforcesMaxSizeOldestFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	oldest := writeCacheFile(t, dir, "a.tar.gz", 100, now.Add(-3*time.Hour))
	middle := writeCacheFile(t, dir, "b.tar.gz", 100, now.Add(-2*time.Hour))
	newest := writeCacheFile(t, dir, "c.tar.gz", 100, now.Add(-time.Hour))

	removed, freed, err := pruneCache(dir, now, 0, 250)
	if err != nil {
		t.Fatalf("pruneCache failed: %v", err)
	}
	if removed != 1 || freed != 100 {
		t.Fatalf("removed=%d freed=%d, want the oldest file only", removed, freed)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("oldest cache file was not removed: %v", err)
	}
	for _, keep := range []string{middle, newest} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("cache file within the limit was removed: %v", err)
		}
	}
}

func TestPruneCacheHandlesMissingDirectory(t *testing.T) {
	removed, freed, err := pruneCache(filepath.Join(t.TempDir(), "missing"), time.Now(), time.Hour, 100)
	if err != nil || removed != 0 || freed != 0 {
		t.Fatalf("pruneCache = (%d, %d, %v), want zeros for a missing directory", removed, freed, err)
	}
}

func TestPruneCacheSkipsDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := writeCacheFile(t, dir, "old.tar.gz", 5, now.Add(-48*time.Hour))

	if _, _, err := pruneCache(dir, now, time.Hour, 0); err != nil {
		t.Fatalf("pruneCache failed: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old file was not removed: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "nested")); err != nil || !info.IsDir() {
		t.Fatalf("nested directory was removed: %v", err)
	}
}

func TestParseByteSize(t *testing.T) {
	tests := map[string]int64{
		"1024":   1024,
		"1KB":    1000,
		"2KiB":   2048,
		"500MB":  500 * 1000 * 1000,
		"1GiB":   1 << 30,
		" 3 kb ": 3000,
	}
	for input, want := range tests {
		got, err := parseByteSize(input)
		if err != nil {
			t.Errorf("parseByteSize(%q) error = %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("parseByteSize(%q) = %d, want %d", input, got, want)
		}
	}
	for _, invalid := range []string{"", "abc", "-5MB", "10XB"} {
		if _, err := parseByteSize(invalid); err == nil {
			t.Errorf("parseByteSize(%q) accepted an invalid value", invalid)
		}
	}
}

func TestPruneCacheSkipsInProgressDownloads(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	part := writeCacheFile(t, dir, "tool-v1.0.0.tar.gz.part", 50, now.Add(-48*time.Hour))

	if _, _, err := pruneCache(dir, now, time.Hour, 10); err != nil {
		t.Fatalf("pruneCache failed: %v", err)
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("in-progress download was removed: %v", err)
	}
}

func TestParseByteSizeRejectsOverflow(t *testing.T) {
	if _, err := parseByteSize("99999999999GiB"); err == nil {
		t.Fatal("expected an overflowing size to be rejected")
	}
}

func TestCacheCleanRejectsNonPositiveThresholdsWithoutWiping(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	keep := writeCacheFile(t, cacheDir, "tool-v1.0.0.tar.gz", 8, time.Now())
	t.Setenv("PPM_CACHE_DIR", cacheDir)

	if err := newCacheCleanCommand().Execute([]string{"--older-than", "0s"}); err == nil {
		t.Fatal("expected --older-than 0s to be rejected")
	}
	if err := newCacheCleanCommand().Execute([]string{"--max-size", "0"}); err == nil {
		t.Fatal("expected --max-size 0 to be rejected")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("cache was wiped despite an invalid threshold: %v", err)
	}
}

func TestCacheCleanWithoutFlagsRemovesEverything(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeCacheFile(t, cacheDir, "tool-v1.0.0.tar.gz", 8, time.Now())
	t.Setenv("PPM_CACHE_DIR", cacheDir)

	if err := newCacheCleanCommand().Execute(nil); err != nil {
		t.Fatalf("cache clean failed: %v", err)
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("cache directory still present: %v", err)
	}
}
