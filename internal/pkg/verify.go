package pkg

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

func verifySignature(file *os.File, encodedSignature, encodedPublicKey string) error {
	// Validate the metadata before touching the archive so malformed sidecars
	// never force a full read of a large download.
	signature, err := base64.StdEncoding.DecodeString(encodedSignature)
	if err != nil {
		return fmt.Errorf("invalid signature encoding: %w", err)
	}
	publicKey, err := base64.StdEncoding.DecodeString(encodedPublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid Ed25519 public key")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// crypto/ed25519 only exposes whole-message verification, so the archive is
	// read into a single buffer. Signature verification is opt-in, and the
	// checksum path stays streaming for the default install route.
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), data, signature) {
		return fmt.Errorf("signature does not match archive")
	}
	// The caller extracts the archive straight after verification, so the
	// reader must be rewound or extraction starts at EOF.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to rewind archive after signature verification: %w", err)
	}
	return nil
}

func verifyChecksum(file *os.File, expected string) error {
	if expected == "" {
		return nil
	}
	expected = strings.TrimPrefix(strings.TrimSpace(expected), "sha256:")
	if len(expected) != sha256.Size*2 {
		return fmt.Errorf("invalid SHA-256 checksum length")
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return fmt.Errorf("invalid SHA-256 checksum: %w", err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("failed to hash archive: %w", err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("checksum mismatch: expected %s, got %s", expected, actual)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to rewind archive: %w", err)
	}
	return nil
}
