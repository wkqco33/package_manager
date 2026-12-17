package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinaryArchiver_ExtractWritesExecutable(t *testing.T) {
	destDir := t.TempDir()
	archiver := &BinaryArchiver{BinName: "my-app"}

	if err := archiver.Extract(strings.NewReader("binary payload"), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(destDir, "my-app"))
	if err != nil {
		t.Fatalf("read extracted binary: %v", err)
	}
	if string(got) != "binary payload" {
		t.Fatalf("extracted content = %q, want %q", got, "binary payload")
	}
}

func TestBinaryArchiver_Link(t *testing.T) {
	extractDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(extractDir, "my-app"), []byte("binary"), 0644); err != nil {
		t.Fatal(err)
	}
	targetLink := filepath.Join(t.TempDir(), "bin", "my-app")

	if err := (&BinaryArchiver{BinName: "my-app"}).Link(extractDir, "my-app", targetLink); err != nil {
		t.Fatalf("Link failed: %v", err)
	}
	if _, err := os.Lstat(targetLink); err != nil {
		t.Fatalf("link not created: %v", err)
	}
}

func TestBinaryArchiver_LinkRejectsMissingBinary(t *testing.T) {
	err := (&BinaryArchiver{BinName: "missing"}).Link(t.TempDir(), "missing", filepath.Join(t.TempDir(), "missing"))
	if err == nil {
		t.Fatal("expected a missing binary to be reported")
	}
}
