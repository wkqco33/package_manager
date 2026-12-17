package pkg

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// GenerateSigningKeyPair creates an Ed25519 key pair for release signing.
// Both values are base64 encoded: the public key is what users put in
// signature_public_key, the private key is the 32-byte seed written by
// `ppm package keygen`.
func GenerateSigningKeyPair() (publicKeyBase64, privateKeyBase64 string, err error) {
	publicKey, privateKey, keyErr := ed25519.GenerateKey(rand.Reader)
	if keyErr != nil {
		return "", "", fmt.Errorf("failed to generate ed25519 key pair: %w", keyErr)
	}
	return base64.StdEncoding.EncodeToString(publicKey),
		base64.StdEncoding.EncodeToString(privateKey.Seed()),
		nil
}

// ParseSigningKey decodes a base64 Ed25519 private key seed.
func ParseSigningKey(encoded string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("invalid signing key encoding: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid signing key length: got %d bytes, want %d", len(seed), ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// SignArchive returns the base64 Ed25519 signature of the archive contents, the
// same form the registry expects in a ".sig" sidecar asset.
func SignArchive(path string, privateKey ed25519.PrivateKey) (string, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid ed25519 private key")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read archive: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, data)), nil
}

// ChecksumLine returns the "sha256sum" style line expected in a ".sha256" sidecar
// for the given archive path.
func ChecksumLine(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("failed to open archive: %w", err)
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("failed to hash archive: %w", err)
	}
	return fmt.Sprintf("%s  %s", hex.EncodeToString(hash.Sum(nil)), filepath.Base(path)), nil
}
