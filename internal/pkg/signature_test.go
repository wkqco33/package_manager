package pkg

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifySignature(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("signed archive")
	path := t.TempDir() + "/archive.bin"
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	signature := ed25519.Sign(privateKey, content)
	if err := verifySignature(file, base64.StdEncoding.EncodeToString(signature), base64.StdEncoding.EncodeToString(publicKey)); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := verifySignature(file, base64.StdEncoding.EncodeToString([]byte("bad")), base64.StdEncoding.EncodeToString(publicKey)); err == nil {
		t.Fatal("invalid signature accepted")
	}
}

func TestVerifySignatureRewindsArchiveForExtraction(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("signed archive")
	path := t.TempDir() + "/archive.bin"
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	signature := ed25519.Sign(privateKey, content)
	if err := verifySignature(file, base64.StdEncoding.EncodeToString(signature), base64.StdEncoding.EncodeToString(publicKey)); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}

	// Extraction reads the archive right after verification, so the reader must be
	// back at offset 0 and still yield the full payload.
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(content) {
		t.Fatalf("reader position after verification = %q, want %q", got, content)
	}
}

func TestVerifySignatureHandlesEmptyArchive(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "empty.bin")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	signature := ed25519.Sign(privateKey, nil)
	if err := verifySignature(file, base64.StdEncoding.EncodeToString(signature), base64.StdEncoding.EncodeToString(publicKey)); err != nil {
		t.Fatalf("empty archive signature rejected: %v", err)
	}
	got, err := io.ReadAll(file)
	if err != nil || len(got) != 0 {
		t.Fatalf("reader after verification = %q, err=%v, want empty at offset 0", got, err)
	}
}

func TestReadArchiveBytesCopiesWholeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.bin")
	content := []byte("archive contents")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	data, err := readArchiveBytes(file)
	if err != nil {
		t.Fatalf("readArchiveBytes failed: %v", err)
	}
	if string(data) != string(content) {
		t.Fatalf("readArchiveBytes = %q, want %q", data, content)
	}
}
