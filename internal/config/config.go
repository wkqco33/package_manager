package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/auth"
	"github.com/wkqco33/package_manager/internal/platform"

	"gopkg.in/yaml.v3"
)

// Config holds the application settings.
type Config struct {
	RegistryURL        string   `yaml:"registry_url"`
	Registries         []string `yaml:"registries,omitempty"`
	TrustedOwners      []string `yaml:"trusted_owners,omitempty"`
	RequireChecksum    bool     `yaml:"require_checksum,omitempty"`
	RequireSignature   bool     `yaml:"require_signature,omitempty"`
	SignaturePublicKey string   `yaml:"signature_public_key,omitempty"`
	AuthToken          string   `yaml:"auth_token"`
	InstallPath        string   `yaml:"install_path"`
}

var ErrConfigNotFound = apperr.New(apperr.CodeConfig, "configuration file not found")

// DefaultConfig returns default settings using platform default paths.
func DefaultConfig() (*Config, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	return &Config{
		RegistryURL: "https://api.github.com",
		InstallPath: paths.BinDir,
	}, nil
}

// SaveConfig creates the config directory and saves config.yaml with secure permissions.
func SaveConfig(cfg *Config) error {
	if cfg == nil {
		return apperr.New(apperr.CodeConfig, "configuration must not be nil")
	}
	configDir, err := EnsureConfigDir()
	if err != nil {
		return err
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return apperr.Wrap(apperr.CodeConfig, err, "failed to format config structure")
	}
	configPath := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to write config file securely")
	}
	if err := os.Chmod(configPath, 0600); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to secure config file")
	}
	return nil
}

// SetValue updates the value of a single config key.
func SetValue(cfg *Config, key, value string) error {
	if cfg == nil {
		return apperr.New(apperr.CodeConfig, "configuration must not be nil")
	}
	switch key {
	case "registry_url":
		cfg.RegistryURL = value
	case "auth_token":
		cfg.AuthToken = value
	case "install_path":
		cfg.InstallPath = value
	case "registries":
		cfg.Registries = parseListValue(value)
	case "trusted_owners":
		cfg.TrustedOwners = parseListValue(value)
	case "require_checksum":
		parsed, err := parseBoolValue(value)
		if err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err, "require_checksum")
		}
		cfg.RequireChecksum = parsed
	case "require_signature":
		parsed, err := parseBoolValue(value)
		if err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err, "require_signature")
		}
		cfg.RequireSignature = parsed
	case "signature_public_key":
		if err := validatePublicKey(value); err != nil {
			return err
		}
		cfg.SignaturePublicKey = strings.TrimSpace(value)
	default:
		return apperr.New(apperr.CodeInvalidInput, "unsupported configuration key: %s", key)
	}
	return nil
}

// parseBoolValue accepts only the literal true/false so a typo cannot silently
// disable a verification flag.
func parseBoolValue(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("must be true or false: %s", value)
	}
}

// parseListValue splits a comma-separated configuration value. An empty value
// clears the list.
func parseListValue(value string) []string {
	items := make([]string, 0)
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	if len(items) == 0 {
		return nil
	}
	return items
}

// validatePublicKey rejects a signature_public_key that could never verify a
// signature, so a typo fails at configuration time.
func validatePublicKey(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return apperr.New(apperr.CodeInvalidInput, "signature_public_key must be base64 encoded")
	}
	if len(decoded) != ed25519.PublicKeySize {
		return apperr.New(apperr.CodeInvalidInput, "signature_public_key must be a %d byte Ed25519 public key", ed25519.PublicKeySize)
	}
	return nil
}

// ReadConfigToken returns the raw auth_token value set in config.yaml.
// Unlike LoadConfig, it does not resolve tokens via environment variables,
// the credential store, or the gh CLI, so ppm auth status can check each source.
func ReadConfigToken() (string, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return "", apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	cfg, err := readRawConfig(paths)
	if err != nil {
		return "", err
	}
	return cfg.AuthToken, nil
}

// LoadRawConfig reads config.yaml without resolving auth tokens from the
// environment, the credential store or the gh CLI. Configuration commands must
// use it so `ppm config set` never persists a resolved token.
func LoadRawConfig() (*Config, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	return readRawConfig(paths)
}

// readRawConfig reads only config.yaml and ignores environment variables and auth sources.
func readRawConfig(paths *platform.Paths) (*Config, error) {
	configPath := filepath.Join(paths.ConfigDir, "config.yaml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrConfigNotFound
		}
		return nil, apperr.Wrap(apperr.CodeFileSystem, err, "failed to read config file")
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, apperr.Wrap(apperr.CodeConfig, err, "failed to parse config.yaml")
	}
	return &cfg, nil
}

// LoadConfig reads config.yaml.
func LoadConfig() (*Config, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}

	cfg, err := readRawConfig(paths)
	if err != nil {
		return nil, err
	}

	// Environment variables take precedence over the config file for safe CI/CD injection.
	if token := os.Getenv("PPM_AUTH_TOKEN"); token != "" {
		cfg.AuthToken = token
	}
	if token := os.Getenv("GITHUB_TOKEN"); token != "" && cfg.AuthToken == "" {
		cfg.AuthToken = token
	}
	if registryURL := os.Getenv("PPM_REGISTRY_URL"); registryURL != "" {
		cfg.RegistryURL = registryURL
	}
	// Without an explicit setting or environment variable, use the OS credential store or gh auth.
	cfg.AuthToken = auth.ResolveToken(cfg.AuthToken)

	// Set default when InstallPath is empty
	if cfg.InstallPath == "" {
		cfg.InstallPath = paths.BinDir
	}

	return cfg, nil
}

// EnsureConfigDir creates the config directory if it does not exist.
func EnsureConfigDir() (string, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return "", apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	if err := os.MkdirAll(paths.ConfigDir, 0755); err != nil {
		return "", apperr.Wrap(apperr.CodeFileSystem, err, "failed to create config directory")
	}
	return paths.ConfigDir, nil
}

// GenerateDefaultConfig creates a default config file.
func GenerateDefaultConfig() error {
	configDir, err := EnsureConfigDir()
	if err != nil {
		return err
	}

	configPath := filepath.Join(configDir, "config.yaml")

	// Skip creation if it already exists
	if _, err := os.Stat(configPath); err == nil {
		return apperr.New(apperr.CodeConfig, "config.yaml already exists")
	} else if !os.IsNotExist(err) {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to inspect config file")
	}

	cfg, err := DefaultConfig()
	if err != nil {
		return err
	}
	return SaveConfig(cfg)
}

// GetPackagesDir returns the package extraction directory path.
func GetPackagesDir() (string, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return "", apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	return paths.PackageDir, nil
}

// GetCacheDir returns the local download cache directory path.
func GetCacheDir() (string, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return "", apperr.Wrap(apperr.CodeFileSystem, err, "could not get platform paths")
	}
	return paths.CacheDir, nil
}
