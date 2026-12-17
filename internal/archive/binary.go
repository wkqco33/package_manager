package archive

import (
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// BinaryArchiver implements pkg.Archiver for a single uncompressed binary.
type BinaryArchiver struct {
	BinName string
}

// Verify that BinaryArchiver implements pkg.Archiver
var _ pkg.Archiver = (*BinaryArchiver)(nil)

// Extract writes the reader's contents directly to destDir/BinName.
func (a *BinaryArchiver) Extract(r io.Reader, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create dest directory")
	}

	target := filepath.Join(destDir, a.BinName)
	outFile, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
	if err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create binary file")
	}
	defer outFile.Close()

	if _, err := io.Copy(outFile, r); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to write binary file")
	}

	return nil
}

// Link symlinks or copies a single binary. (Similar to TarArchiver.Link)
func (a *BinaryArchiver) Link(extractedDir, binName, targetLinkPath string) error {
	srcFile := filepath.Join(extractedDir, a.BinName)
	if _, err := os.Stat(srcFile); os.IsNotExist(err) {
		return apperr.New(apperr.CodeArchive, "executable %s not found in directory %s", a.BinName, extractedDir)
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
