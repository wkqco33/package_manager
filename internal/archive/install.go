package archive

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
)

// installExecutable copies the executable at src to the dst path.
//
// When dst is the currently running binary (for example, when ppm updates itself),
// Windows does not allow the file to be deleted or overwritten. However, renaming
// is allowed, so the existing file is moved to ".old" and the new binary is written
// to the original path. The leftover ".old" file is cleaned up on the next update.
func installExecutable(src, dst string) error {
	backup := dst + ".old"
	hasBackup := false

	if _, err := os.Stat(dst); err == nil {
		// Remove any leftover backup file from a previous run first.
		_ = os.Remove(backup)

		// Always try renaming the existing binary to the backup path (rename works even while running)
		if err := os.Rename(dst, backup); err == nil {
			hasBackup = true
		} else {
			// If rename fails, try deleting it directly.
			if err := os.Remove(dst); err != nil {
				return apperr.Wrap(apperr.CodeFileSystem, err, "failed to move or remove existing executable")
			}
		}
	}

	// Copy the new binary to the target path
	if err := copyFileContents(src, dst); err != nil {
		// If an error occurs during copy, attempt to restore the backup when it exists
		if hasBackup {
			_ = os.Rename(backup, dst)
		}
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to copy executable contents")
	}

	// Clean up the backup file after a successful replacement (failure is still treated as success overall)
	if hasBackup {
		_ = os.Remove(backup)
	}

	return nil
}

// copyFileContents copies the contents of the src file to dst.
func copyFileContents(src, dst string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()

	destination, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destination.Close()

	if _, err := io.Copy(destination, source); err != nil {
		return err
	}
	return nil
}

// findAndLinkExecutable finds executable candidates in extractedDir and creates a link at targetLinkPath by priority.
func findAndLinkExecutable(extractedDir, binName, targetLinkPath string) error {
	var candidates []string

	// Scan all files and collect executable candidates
	filepath.Walk(extractedDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}

		// Limit depth (search up to 3 levels)
		rel, _ := filepath.Rel(extractedDir, path)
		if len(strings.Split(filepath.ToSlash(rel), "/")) > 3 {
			return nil
		}

		// Check whether the file is executable
		isExec := false
		if runtime.GOOS == "windows" {
			isExec = strings.HasSuffix(strings.ToLower(info.Name()), ".exe")
		} else {
			// Unix: check the execute bit (x)
			isExec = (info.Mode() & 0111) != 0
		}

		if isExec {
			candidates = append(candidates, path)
		} else if info.Name() == binName {
			// Include the file if its name matches exactly even without execute permission (it will be chmodded later)
			candidates = append(candidates, path)
		}

		return nil
	})

	var srcFile string
	if len(candidates) > 0 {
		// Priority 1: file matching binName exactly
		for _, c := range candidates {
			if filepath.Base(c) == binName {
				srcFile = c
				break
			}
		}

		// Priority 2: file whose name contains binName (case-insensitive)
		if srcFile == "" {
			for _, c := range candidates {
				if strings.Contains(strings.ToLower(filepath.Base(c)), strings.ToLower(binName)) {
					srcFile = c
					break
				}
			}
		}

		// Priority 3: if there is only one executable, choose it
		if srcFile == "" && len(candidates) == 1 {
			srcFile = candidates[0]
		}

		// Priority 4: when binName is "ppm", prefer files containing "ppm" (for this project)
		if srcFile == "" && (binName == "ppm" || binName == "package_manager") {
			for _, c := range candidates {
				base := strings.ToLower(filepath.Base(c))
				if base == "ppm" || base == "ppm.exe" {
					srcFile = c
					break
				}
			}
		}
	}

	if srcFile == "" {
		msg := fmt.Sprintf("executable %s not found in extracted directory %s", binName, extractedDir)
		if len(candidates) > 0 {
			var names []string
			for _, c := range candidates {
				rel, _ := filepath.Rel(extractedDir, c)
				names = append(names, rel)
			}
			msg += fmt.Sprintf(" (found other executables: %s)", strings.Join(names, ", "))
		}
		return apperr.New(apperr.CodeArchive, "%s", msg)
	}

	if err := os.MkdirAll(filepath.Dir(targetLinkPath), 0755); err != nil {
		return err
	}

	// Grant execute permission on the original file
	os.Chmod(srcFile, 0755)

	if runtime.GOOS == "windows" {
		// Safely replace the running binary as well.
		return installExecutable(srcFile, targetLinkPath)
	}

	// Remove the existing link/file and create a symbolic link
	if _, err := os.Stat(targetLinkPath); err == nil {
		os.Remove(targetLinkPath)
	}
	if err := os.Symlink(srcFile, targetLinkPath); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to link executable")
	}
	return nil
}
