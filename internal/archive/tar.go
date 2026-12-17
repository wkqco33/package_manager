package archive

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wkqco33/package_manager/internal/apperr"
	"github.com/wkqco33/package_manager/internal/logger"
	"github.com/wkqco33/package_manager/internal/pkg"
)

// TarArchiver implements pkg.Archiver for .tar.gz archives.
type TarArchiver struct {
	// SymlinksSupported overrides the platform default (nil means: unsupported
	// on Windows, supported elsewhere) so callers and tests can control it.
	SymlinksSupported *bool
}

// supportsSymlinks reports whether symlink entries can be created. Windows
// cannot create them without elevated privileges, so those entries are skipped
// with a warning instead of failing the whole install.
func (a *TarArchiver) supportsSymlinks() bool {
	if a.SymlinksSupported != nil {
		return *a.SymlinksSupported
	}
	return runtime.GOOS != "windows"
}

// Verify that TarArchiver implements pkg.Archiver
var _ pkg.Archiver = (*TarArchiver)(nil)

// Extract unpacks the .tar.gz archive from r into destDir.
func (a *TarArchiver) Extract(r io.Reader, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create dest directory")
	}

	gzr, err := gzip.NewReader(r)
	if err != nil {
		return apperr.Wrap(apperr.CodeArchive, err, "failed to create gzip reader")
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	dirsCreated := make(map[string]bool)
	dirsCreated[destDir] = true

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "failed to read tar header")
		}

		target, err := archiveTargetPath(destDir, header.Name)
		if err != nil {
			return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive path %q", header.Name)
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := ensureNoSymlinkPath(destDir, target); err != nil {
				return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive directory %q", header.Name)
			}
			if !dirsCreated[target] {
				if err := os.MkdirAll(target, 0755); err != nil {
					return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create dir in archive")
				}
				dirsCreated[target] = true
			}
		case tar.TypeReg:
			if err := ensureNoSymlinkPath(destDir, target); err != nil {
				return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive file %q", header.Name)
			}
			// Ensure the parent directory exists
			parent := filepath.Dir(target)
			if !dirsCreated[parent] {
				if err := os.MkdirAll(parent, 0755); err != nil {
					return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create parent dir")
				}
				dirsCreated[parent] = true
			}

			// Use the mode value from the tar header
			outFile, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(header.Mode))
			if err != nil {
				return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create file")
			}

			bw := bufio.NewWriterSize(outFile, 64*1024)
			n, copyErr := io.Copy(bw, io.LimitReader(tr, maxExtractedFileSize+1))
			if copyErr != nil {
				outFile.Close()
				return apperr.Wrap(apperr.CodeFileSystem, copyErr, "failed to write file")
			}
			if n > maxExtractedFileSize {
				outFile.Close()
				return apperr.New(apperr.CodeArchive, "archive member %q exceeds the maximum extracted file size", header.Name)
			}
			if err := bw.Flush(); err != nil {
				outFile.Close()
				return apperr.Wrap(apperr.CodeFileSystem, err, "failed to flush file")
			}
			outFile.Close()
		case tar.TypeSymlink:
			// Validate first even on Windows, where links cannot be created, so that dangerous
			// archives are not silently accepted.
			if err := ensureNoSymlinkPath(destDir, target); err != nil {
				return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive symlink %q", header.Name)
			}
			if filepath.IsAbs(header.Linkname) {
				return apperr.New(apperr.CodeArchive, "absolute archive symlink target %q is not allowed", header.Linkname)
			}
			linkTarget := filepath.Join(filepath.Dir(target), header.Linkname)
			if err := ensureWithinRoot(destDir, linkTarget); err != nil {
				return apperr.Wrap(apperr.CodeArchive, err, "unsafe archive symlink target %q", header.Linkname)
			}
			if !a.supportsSymlinks() {
				logger.Warn("skipping symbolic link %q: symbolic links are not supported on this platform", header.Name)
				continue
			}
			if err := os.Symlink(header.Linkname, target); err != nil {
				return apperr.Wrap(apperr.CodeFileSystem, err, "failed to create symlink %s", header.Name)
			}
		}
	}
	return nil
}

func archiveTargetPath(root, name string) (string, error) {
	targetAbs, err := filepath.Abs(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	if err := ensureWithinRoot(root, targetAbs); err != nil {
		return "", err
	}
	return targetAbs, nil
}

func ensureWithinRoot(root, target string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("path escapes destination directory")
	}
	return nil
}

func ensureNoSymlinkPath(root, target string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil {
		return err
	}
	current := rootAbs
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "." || part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path contains symbolic link: %s", current)
		}
	}
	return nil
}

// Link creates a symbolic link or copies the binary.
func (a *TarArchiver) Link(extractedDir, binName, targetLinkPath string) error {
	return findAndLinkExecutable(extractedDir, binName, targetLinkPath)
}
