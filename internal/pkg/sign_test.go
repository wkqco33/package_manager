package pkg

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateSigningKeyPairProducesUsableKeys(t *testing.T) {
	publicKey, privateKey, err := GenerateSigningKeyPair()
	if err != nil {
		t.Fatalf("GenerateSigningKeyPair failed: %v", err)
	}
	parsed, err := ParseSigningKey(privateKey)
	if err != nil {
		t.Fatalf("ParseSigningKey failed: %v", err)
	}
	decodedPublic, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(decodedPublic) != ed25519.PublicKeySize {
		t.Fatalf("public key = %q, want %d base64 bytes", publicKey, ed25519.PublicKeySize)
	}

	archivePath := filepath.Join(t.TempDir(), "tool_linux_amd64.tar.gz")
	content := []byte("archive payload")
	if err := os.WriteFile(archivePath, content, 0644); err != nil {
		t.Fatal(err)
	}
	signature, err := SignArchive(archivePath, parsed)
	if err != nil {
		t.Fatalf("SignArchive failed: %v", err)
	}

	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := verifySignature(file, signature, publicKey); err != nil {
		t.Fatalf("signature produced by SignArchive was rejected: %v", err)
	}
}

func TestSignArchiveDetectsTampering(t *testing.T) {
	publicKey, privateKey, err := GenerateSigningKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseSigningKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "tool.tar.gz")
	if err := os.WriteFile(archivePath, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	signature, err := SignArchive(archivePath, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archivePath, []byte("tampered"), 0644); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := verifySignature(file, signature, publicKey); err == nil {
		t.Fatal("tampered archive was accepted")
	}
}

func TestParseSigningKeyRejectsBadInput(t *testing.T) {
	for name, encoded := range map[string]string{
		"not base64": "not base64 !!",
		"wrong size": base64.StdEncoding.EncodeToString([]byte("short")),
		"empty":      "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSigningKey(encoded); err == nil {
				t.Fatal("expected invalid key material to be rejected")
			}
		})
	}
}

func TestChecksumLineMatchesSidecarFormat(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "tool_linux_amd64.tar.gz")
	content := []byte("archive payload")
	if err := os.WriteFile(archivePath, content, 0644); err != nil {
		t.Fatal(err)
	}

	line, err := ChecksumLine(archivePath)
	if err != nil {
		t.Fatalf("ChecksumLine failed: %v", err)
	}
	sum := sha256.Sum256(content)
	want := hex.EncodeToString(sum[:]) + "  tool_linux_amd64.tar.gz"
	if line != want {
		t.Fatalf("ChecksumLine = %q, want %q", line, want)
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || len(fields[0]) != 64 {
		t.Fatalf("checksum line is not parseable by the registry: %q", line)
	}
}

func TestVerifyChecksumAcceptsGeneratedSidecar(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "tool.tar.gz")
	if err := os.WriteFile(archivePath, []byte("archive payload"), 0644); err != nil {
		t.Fatal(err)
	}
	line, err := ChecksumLine(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := verifyChecksum(file, strings.Fields(line)[0]); err != nil {
		t.Fatalf("generated checksum was rejected by verifyChecksum: %v", err)
	}
}
