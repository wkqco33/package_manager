package platform

import (
	"os"
	"path/filepath"
	"runtime"
)

// Paths defines the standard ppm directory paths.
type Paths struct {
	ConfigDir  string
	BinDir     string
	PackageDir string
	CacheDir   string
}

// GetPaths returns the standard paths for the current operating system.
func GetPaths() (*Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	var configDir string
	var binDir string
	var cacheDir string

	switch runtime.GOOS {
	case "windows":
		// Windows: %AppData%/ppm
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		configDir = filepath.Join(appData, "ppm")
		binDir = filepath.Join(home, ".local", "bin") // No standard user bin dir on Windows; use .local/bin

		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		cacheDir = filepath.Join(localAppData, "ppm", "cache")
	case "darwin":
		// macOS: ~/Library/Application Support/ppm
		configDir = filepath.Join(home, "Library", "Application Support", "ppm")
		binDir = filepath.Join(home, ".local", "bin")
		cacheDir = filepath.Join(home, "Library", "Caches", "ppm")
	default:
		// Linux/Unix: ~/.config/ppm
		configDir = filepath.Join(home, ".config", "ppm")
		binDir = filepath.Join(home, ".local", "bin")
		cacheDir = filepath.Join(home, ".cache", "ppm")
	}

	// Explicit PPM path overrides always take precedence over OS defaults.
	if value := os.Getenv("PPM_CONFIG_DIR"); value != "" {
		configDir = value
	} else if value := os.Getenv("XDG_CONFIG_HOME"); value != "" && runtime.GOOS != "windows" {
		configDir = filepath.Join(value, "ppm")
	}
	if value := os.Getenv("PPM_INSTALL_DIR"); value != "" {
		binDir = value
	}
	if value := os.Getenv("PPM_CACHE_DIR"); value != "" {
		cacheDir = value
	} else if value := os.Getenv("XDG_CACHE_HOME"); value != "" && runtime.GOOS != "windows" {
		cacheDir = filepath.Join(value, "ppm")
	}

	return &Paths{
		ConfigDir:  configDir,
		BinDir:     binDir,
		PackageDir: filepath.Join(configDir, "packages"),
		CacheDir:   cacheDir,
	}, nil
}

// ExecutableName returns the platform-specific executable name.
func ExecutableName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}
