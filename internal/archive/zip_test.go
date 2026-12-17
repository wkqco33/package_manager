package archive

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// createZip builds an in-memory zip archive from the supplied entries.
func createZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 || entry.forceUnixMode {
			header.SetMode(entry.mode)
		}
		writer, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zipEntry struct {
	name string
	body string
	mode os.FileMode
	// forceUnixMode writes the mode even when it is zero, which produces a
	// Unix-created entry without permission bits.
	forceUnixMode bool
}

// patchZipUncompressedSize rewrites the declared sizes of one central directory
// entry so tests can simulate an archive bomb without allocating the payload.
func patchZipUncompressedSize(t *testing.T, data []byte, name string, size uint32) []byte {
	t.Helper()
	signature := []byte{'P', 'K', 1, 2}
	for i := 0; i+46 <= len(data); i++ {
		if !bytes.Equal(data[i:i+4], signature) {
			continue
		}
		nameLen := int(binary.LittleEndian.Uint16(data[i+28 : i+30]))
		if i+46+nameLen > len(data) {
			break
		}
		if string(data[i+46:i+46+nameLen]) != name {
			continue
		}
		binary.LittleEndian.PutUint32(data[i+20:i+24], size)
		binary.LittleEndian.PutUint32(data[i+24:i+28], size)
		return data
	}
	t.Fatalf("zip entry %q not found in central directory", name)
	return nil
}

func TestZipArchiver_Extract(t *testing.T) {
	archiveData := createZip(t, []zipEntry{
		{name: "app", body: "binary", mode: 0755},
		{name: "subdir/inner.txt", body: "inner content", mode: 0644},
	})
	destDir := t.TempDir()

	if err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	for name, want := range map[string]string{"app": "binary", "subdir/inner.txt": "inner content"} {
		got, err := os.ReadFile(filepath.Join(destDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestZipArchiver_RejectsUnsafePaths(t *testing.T) {
	tests := map[string]string{
		"parent traversal":        "../escape.txt",
		"nested parent traversal": "nested/../../escape.txt",
	}

	for name, member := range tests {
		t.Run(name, func(t *testing.T) {
			archiveData := createZip(t, []zipEntry{{name: member, body: "evil", mode: 0644}})
			destDir := t.TempDir()
			if err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), destDir); err == nil {
				t.Fatal("expected unsafe archive path to be rejected")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(destDir), "escape.txt")); !os.IsNotExist(err) {
				t.Fatalf("archive wrote outside destination: %v", err)
			}
		})
	}
}

func TestZipArchiver_NeutralizesAbsoluteMemberPath(t *testing.T) {
	archiveData := createZip(t, []zipEntry{{name: "/tmp/ppm-escape.txt", body: "evil", mode: 0644}})
	destDir := t.TempDir()

	if err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if _, err := os.Stat("/tmp/ppm-escape.txt"); !os.IsNotExist(err) {
		t.Fatalf("absolute member name escaped the destination: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "tmp", "ppm-escape.txt")); err != nil {
		t.Fatalf("member was not contained under the destination: %v", err)
	}
}

func TestZipArchiver_RejectsOversizedMember(t *testing.T) {
	archiveData := createZip(t, []zipEntry{{name: "big.bin", body: "payload", mode: 0644}})
	patchZipUncompressedSize(t, archiveData, "big.bin", uint32(maxExtractedFileSize+1))

	err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), t.TempDir())
	if err == nil {
		t.Fatal("expected a member above the extraction limit to be rejected")
	}
}

func TestZipArchiver_StripsSpecialModeBits(t *testing.T) {
	archiveData := createZip(t, []zipEntry{{name: "setuid-bin", body: "binary", mode: os.ModeSetuid | 0755}})

	destDir := t.TempDir()
	if err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	info, err := os.Stat(filepath.Join(destDir, "setuid-bin"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		t.Fatalf("extracted mode %v kept special bits from the archive", info.Mode())
	}
}

func TestZipArchiver_Link(t *testing.T) {
	extractDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(extractDir, "my-app"), []byte("binary"), 0755); err != nil {
		t.Fatal(err)
	}
	targetLink := filepath.Join(t.TempDir(), "bin", "my-app")

	if err := (&ZipArchiver{}).Link(extractDir, "my-app", targetLink); err != nil {
		t.Fatalf("Link failed: %v", err)
	}
	if _, err := os.Lstat(targetLink); err != nil {
		t.Fatalf("link not created: %v", err)
	}
}

func TestZipArchiver_DefaultPermWhenArchiveHasNoModeBits(t *testing.T) {
	archiveData := createZip(t, []zipEntry{{name: "no-mode.txt", body: "payload", forceUnixMode: true}})
	destDir := t.TempDir()

	if err := (&ZipArchiver{}).Extract(bytes.NewReader(archiveData), destDir); err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(filepath.Join(destDir, "no-mode.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0644 {
		t.Fatalf("extracted file mode = %o, want 644", perm)
	}
}
