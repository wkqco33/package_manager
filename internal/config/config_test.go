package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wkqco33/package_manager/internal/platform"
)

// setupTempHome sets environment variables so ppm standard paths point to a temp dir on every OS.
// os.UserHomeDir() uses HOME on Unix and USERPROFILE on Windows, so both are set,
// and APPDATA stays empty so platform.GetPaths() derives home/AppData/Roaming.
func setupTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)        // Unix
	t.Setenv("USERPROFILE", home) // Windows (os.UserHomeDir)
	t.Setenv("APPDATA", "")       // GetPaths derives home/AppData/Roaming
	for _, name := range []string{
		"PPM_CONFIG_DIR",
		"PPM_INSTALL_DIR",
		"PPM_CACHE_DIR",
		"XDG_CONFIG_HOME",
		"XDG_CACHE_HOME",
	} {
		t.Setenv(name, "")
	}
	return home
}

func TestSetValueAndSaveConfig(t *testing.T) {
	setupTempHome(t)

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig() error = %v", err)
	}
	if err := SetValue(cfg, "auth_token", "secret-token"); err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if err := SetValue(cfg, "registry_url", "https://registry.example.com"); err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}

	loaded, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if loaded.RegistryURL != "https://registry.example.com" {
		t.Errorf("RegistryURL = %q, want updated URL", loaded.RegistryURL)
	}
	if loaded.AuthToken != "secret-token" {
		t.Errorf("AuthToken = %q, want updated token", loaded.AuthToken)
	}
	if loaded.InstallPath != cfg.InstallPath {
		t.Errorf("InstallPath = %q, want %q", loaded.InstallPath, cfg.InstallPath)
	}
}

func TestSetValueRejectsUnknownKey(t *testing.T) {
	if err := SetValue(&Config{}, "unknown", "value"); err == nil {
		t.Fatal("SetValue() error = nil, want unsupported key error")
	}
}

func TestSaveConfigUsesSecurePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	setupTempHome(t)
	if err := SaveConfig(&Config{RegistryURL: "https://api.github.com"}); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}

	paths, err := platform.GetPaths()
	if err != nil {
		t.Fatalf("GetPaths() error = %v", err)
	}
	info, err := os.Stat(filepath.Join(paths.ConfigDir, "config.yaml"))
	if err != nil {
		t.Fatalf("Stat(config.yaml) error = %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Errorf("config permissions = %o, want 600", got)
	}
}

func TestGenerateAndLoadConfig(t *testing.T) {
	// Set up a temporary HOME directory (OS-independent)
	tmpHome := setupTempHome(t)

	// 1. Test config file creation
	err := GenerateDefaultConfig()
	if err != nil {
		t.Fatalf("Expected nil err, got %v", err)
	}

	paths, err := platform.GetPaths()
	if err != nil {
		t.Fatalf("Failed to get platform paths: %v", err)
	}

	configPath := filepath.Join(paths.ConfigDir, "config.yaml")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Fatalf("Config file was not created at %s", configPath)
	}

	// 2. Test config file parsing
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	if cfg.RegistryURL != "https://api.github.com" {
		t.Errorf("Expected registry_url to be https://api.github.com, got %s", cfg.RegistryURL)
	}

	expectedInstallPath := filepath.Join(tmpHome, ".local", "bin")
	if cfg.InstallPath != expectedInstallPath {
		t.Errorf("Expected install_path to be %s, got %s", expectedInstallPath, cfg.InstallPath)
	}
}

// ReadConfigToken must return only the raw auth_token from config.yaml.
// LoadConfig also applies environment variables, the credential store, and the gh CLI,
// so ppm auth status could not tell which source detected a token.
func TestReadConfigTokenIgnoresResolvedSources(t *testing.T) {
	setupTempHome(t)

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig() error = %v", err)
	}
	if err := SetValue(cfg, "auth_token", "config-token"); err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	t.Setenv("PPM_AUTH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "environment-token")

	token, err := ReadConfigToken()
	if err != nil {
		t.Fatalf("ReadConfigToken() error = %v", err)
	}
	if token != "config-token" {
		t.Errorf("ReadConfigToken() = %q, want config-token", token)
	}

	// LoadConfig prefers environment variables, so the resolved value differs.
	loaded, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if loaded.AuthToken != "environment-token" {
		t.Errorf("LoadConfig().AuthToken = %q, want environment-token", loaded.AuthToken)
	}
}

func TestReadConfigTokenWithoutConfigFile(t *testing.T) {
	setupTempHome(t)

	if _, err := ReadConfigToken(); !errors.Is(err, ErrConfigNotFound) {
		t.Fatalf("ReadConfigToken() error = %v, want ErrConfigNotFound", err)
	}
}

func TestSetValueSupportsAllConfigurationKeys(t *testing.T) {
	cfg := &Config{}

	if err := SetValue(cfg, "registry_url", "https://api.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "registries", " https://mirror.example.com , https://backup.example.com "); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "trusted_owners", "wkqco33, partner"); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "require_checksum", "true"); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "require_signature", "TRUE"); err != nil {
		t.Fatal(err)
	}
	publicKey := make([]byte, ed25519.PublicKeySize)
	encoded := base64.StdEncoding.EncodeToString(publicKey)
	if err := SetValue(cfg, "signature_public_key", encoded); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "install_path", "/usr/local/bin"); err != nil {
		t.Fatal(err)
	}

	if cfg.RegistryURL != "https://api.example.com" || cfg.InstallPath != "/usr/local/bin" {
		t.Fatalf("string keys not applied: %+v", cfg)
	}
	if len(cfg.Registries) != 2 || cfg.Registries[1] != "https://backup.example.com" {
		t.Fatalf("registries = %v, want trimmed entries", cfg.Registries)
	}
	if len(cfg.TrustedOwners) != 2 || cfg.TrustedOwners[0] != "wkqco33" {
		t.Fatalf("trusted_owners = %v, want trimmed entries", cfg.TrustedOwners)
	}
	if !cfg.RequireChecksum || !cfg.RequireSignature {
		t.Fatalf("boolean keys not applied: %+v", cfg)
	}
	if cfg.SignaturePublicKey != encoded {
		t.Fatalf("signature_public_key = %q, want %q", cfg.SignaturePublicKey, encoded)
	}
}

func TestSetValueClearsListsWithEmptyValue(t *testing.T) {
	cfg := &Config{Registries: []string{"https://mirror.example.com"}, TrustedOwners: []string{"owner"}}

	if err := SetValue(cfg, "registries", ""); err != nil {
		t.Fatal(err)
	}
	if err := SetValue(cfg, "trusted_owners", " , "); err != nil {
		t.Fatal(err)
	}
	if cfg.Registries != nil || cfg.TrustedOwners != nil {
		t.Fatalf("lists were not cleared: %+v", cfg)
	}
}

func TestSetValueRejectsInvalidValues(t *testing.T) {
	tests := map[string]struct {
		key, value string
	}{
		"non boolean checksum flag":  {key: "require_checksum", value: "yes"},
		"non boolean signature flag": {key: "require_signature", value: "maybe"},
		"not base64 public key":      {key: "signature_public_key", value: "not base64 !!"},
		"short public key":           {key: "signature_public_key", value: base64.StdEncoding.EncodeToString([]byte("short"))},
		"unknown key":                {key: "unknown_key", value: "value"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if err := SetValue(&Config{}, tc.key, tc.value); err == nil {
				t.Fatal("expected an invalid value to be rejected")
			}
		})
	}
}
