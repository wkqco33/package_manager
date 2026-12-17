package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestTarArchiver_Extract(t *testing.T) {
	// Build an in-memory mock tar.gz
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)

	files := []struct {
		Name string
		Body string
	}{
		{"test.txt", "hello world"},
		{"subdir/inner.txt", "inner content"},
	}

	for _, file := range files {
		hdr := &tar.Header{
			Name: file.Name,
			Mode: 0644,
			Size: int64(len(file.Body)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(file.Body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gzw.Close()

	// Temporary directory for extraction
	tmpDir, err := os.MkdirTemp("", "ppm-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	archiver := &TarArchiver{}
	if err := archiver.Extract(&buf, tmpDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	// Verify files
	for _, file := range files {
		path := filepath.Join(tmpDir, file.Name)
		content, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("File %s not found: %v", file.Name, err)
			continue
		}
		if string(content) != file.Body {
			t.Errorf("File %s content mismatch: got %s, want %s", file.Name, string(content), file.Body)
		}
	}
}

func TestTarArchiver_RejectsUnsafePaths(t *testing.T) {
	tmpDir := t.TempDir()
	outside := filepath.Join(tmpDir, "escape.txt")

	tests := []struct {
		name   string
		header tar.Header
	}{
		{
			name:   "parent traversal",
			header: tar.Header{Name: "../escape.txt", Mode: 0644, Size: 4},
		},
		{
			name:   "nested parent traversal",
			header: tar.Header{Name: "nested/../../escape.txt", Mode: 0644, Size: 4},
		},
		{
			name:   "external symlink",
			header: tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "../../escape.txt"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			destDir := t.TempDir()
			archiveData := createTarGZ(t, []tar.Header{tt.header}, []string{"evil"})
			err := (&TarArchiver{}).Extract(bytes.NewReader(archiveData), destDir)
			if err == nil {
				t.Fatal("expected unsafe archive path to be rejected")
			}
			if _, statErr := os.Stat(outside); !os.IsNotExist(statErr) {
				t.Fatalf("archive wrote outside destination: %v", statErr)
			}
		})
	}
}

func createTarGZ(t *testing.T, headers []tar.Header, bodies []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for i, header := range headers {
		if err := tw.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == 0 || header.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(bodies[i])); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTarArchiver_Link(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ppm-link-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	// Case 1: Binary in top level
	binName := "my-app"
	binPath := filepath.Join(tmpDir, binName)
	if err := os.WriteFile(binPath, []byte("binary"), 0755); err != nil {
		t.Fatal(err)
	}

	targetDir := filepath.Join(tmpDir, "bin")
	targetLink := filepath.Join(targetDir, binName)

	archiver := &TarArchiver{}
	if err := archiver.Link(tmpDir, binName, targetLink); err != nil {
		t.Fatalf("Link failed: %v", err)
	}

	if _, err := os.Lstat(targetLink); err != nil {
		t.Errorf("Link not created: %v", err)
	}

	// Case 2: Binary in nested directory (common for GitHub tarballs)
	nestedDir := filepath.Join(tmpDir, "owner-repo-sha")
	if err := os.MkdirAll(nestedDir, 0755); err != nil {
		t.Fatal(err)
	}
	nestedBinPath := filepath.Join(nestedDir, "nested-app")
	if err := os.WriteFile(nestedBinPath, []byte("nested-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	nestedTargetLink := filepath.Join(targetDir, "nested-app")
	if err := archiver.Link(tmpDir, "nested-app", nestedTargetLink); err != nil {
		t.Fatalf("Nested link failed: %v", err)
	}

	if _, err := os.Lstat(nestedTargetLink); err != nil {
		t.Errorf("Nested link not created: %v", err)
	}
}

func TestTarArchiverSkipsSymlinksWhenUnsupported(t *testing.T) {
	old := symlinksSupported
	t.Cleanup(func() { symlinksSupported = old })
	symlinksSupported = false

	data := createTarGZ(t, []tar.Header{
		{Name: "tool", Mode: 0755, Size: 6},
		{Name: "tool-link", Typeflag: tar.TypeSymlink, Linkname: "tool"},
	}, []string{"binary"})

	destDir := t.TempDir()
	if err := (&TarArchiver{}).Extract(bytes.NewReader(data), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "tool")); err != nil {
		t.Fatalf("regular file was not extracted: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(destDir, "tool-link")); !os.IsNotExist(err) {
		t.Fatalf("symlink entry was created even though symlinks are unsupported: %v", err)
	}
}
